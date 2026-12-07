package controller

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxFeaturePatchBytes is how much of the feature's patch the prompt carries.
// The reviewer reads the rest from the working tree, which is the tree under
// review.
const maxFeaturePatchBytes = 48 << 10

// maxFeatureFiles is how many changed files the prompt lists.
const maxFeatureFiles = 300

// featureReviewAttempt is the attempt_id a feature review's reply carries. The
// review belongs to no attempt, so the reply names this fixed word instead.
const featureReviewAttempt = "feature-review"

type changedFile struct {
	Path           string
	Added, Removed int
}

type featureReviewData struct {
	ID, PatchHash, Tree string
	Tasks               int
	// Root and Conventions name the project's rules file, when the run has one.
	Root, Conventions string
	Files             []changedFile
	// Resumed is set when the patch starts at a resume, not at the build's
	// start. Carried names the tasks built before it, which are not in the patch.
	Resumed bool
	Carried []string
	Patch   string
}

// featureReviewPrompt asks the reviewer for one review of everything the run
// built, judged against the codebase's own conventions and architecture.
func featureReviewPrompt(p featureReviewData) string {
	var b strings.Builder
	if p.Resumed {
		fmt.Fprintf(&b, "Review the changes this run made since it resumed. These tasks were built before the feature review was on and are not in the patch: %s.\n\n", strings.Join(p.Carried, ", "))
	} else {
		fmt.Fprintf(&b, "Review the whole feature this run built: every change since the build started, across all %d tasks.\n\n", p.Tasks)
	}
	b.WriteString("Judge it against the codebase's own conventions and architecture: consistency with existing patterns, " +
		"duplicated logic, two tasks solving one problem in different ways, code in the wrong layer, and missing tests for new behaviour.")
	if p.Conventions != "" {
		fmt.Fprintf(&b, " Read %s/%s first; it holds this project's rules.", p.Root, p.Conventions)
	}
	b.WriteString("\n\nDo not edit files. Read any file in the working tree you need; it is exactly the tree under review.\n\n")
	b.WriteString("Changed files, with lines added and removed:\n")
	for i, f := range p.Files {
		if i == maxFeatureFiles {
			fmt.Fprintf(&b, "and %d more files; see the working tree\n", len(p.Files)-maxFeatureFiles)
			break
		}
		fmt.Fprintf(&b, "%s +%d -%d\n", f.Path, f.Added, f.Removed)
	}
	if len(p.Files) == 0 {
		b.WriteString("(none)\n")
	}
	b.WriteString("\nReply with ONE JSON object and nothing else:\n\n")
	fmt.Fprintf(&b, "{\"schema_version\":1,\"job_id\":%q,\"attempt_id\":%q,\"patch_hash\":%q,\"tree_hash\":%q,\n \"status\":\"passed|changes_requested|failed\",\n \"findings\":[{\"severity\":\"high|medium|low\",\"path\":\"file\",\"disposition\":\"open\",\"message\":\"what is wrong\",\"start_line\":null,\"end_line\":null}]}\n\n",
		p.ID, featureReviewAttempt, p.PatchHash, p.Tree)
	b.WriteString("changes_requested must list at least one finding. passed cannot carry an open finding of severity high or critical.\n\nThe patch:\n\n")
	b.WriteString(cutFeaturePatch(p.Patch))
	return b.String()
}

// cutFeaturePatch keeps the patch to maxFeaturePatchBytes, cut on a character
// boundary, and says so when it cut.
func cutFeaturePatch(patch string) string {
	if len(patch) <= maxFeaturePatchBytes {
		return patch
	}
	end := maxFeaturePatchBytes
	for end > 0 && !utf8.RuneStart(patch[end]) {
		end--
	}
	return patch[:end] + "\n[patch cut here at 48 KiB; the rest is in the working tree]\n"
}

// changedFiles reads the files a rendered patch changes, with their added and
// removed line counts, in the patch's order.
func changedFiles(patch string) []changedFile {
	var files []changedFile
	const header = "diff --tandem a/"
	inBody := false // past the "---" and "+++" lines of the current file
	seenOld := false
	for _, line := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(line, header):
			// The rest is "PATH b/PATH", so the path is half of what is left
			// once the three characters of " b/" are taken out.
			rest := strings.TrimPrefix(line, header)
			name := rest[:max(0, (len(rest)-3)/2)]
			files = append(files, changedFile{Path: name})
			inBody, seenOld = false, false
		case len(files) == 0:
		case !inBody && strings.HasPrefix(line, "--- "):
			seenOld = true
		case !inBody && seenOld && strings.HasPrefix(line, "+++ "):
			inBody = true
		case inBody && strings.HasPrefix(line, "+"):
			files[len(files)-1].Added++
		case inBody && strings.HasPrefix(line, "-"):
			files[len(files)-1].Removed++
		}
	}
	return files
}
