package controller

// ExportManifest describes an export. Together with the artifacts beside it, it
// is enough to read the run's history with the source store gone.
type ExportManifest struct {
	Version    int    `json:"version"`
	RunID      string `json:"run_id"`
	CheckoutID string `json:"checkout_id"`
	State      string `json:"state"`
	PauseCode  string `json:"pause_code,omitempty"`
	// ResumedFrom is the run this one resumed. Its carried tasks name that
	// run's accepted attempts, whose evidence is in that run's export.
	ResumedFrom string          `json:"resumed_from,omitempty"`
	Tasks       []ExportTask    `json:"tasks"`
	Attempts    []ExportAttempt `json:"attempts"`
	Effects     []ExportEffect  `json:"effects"`
	// FeatureReviews lists the run's reviews of the whole feature, which are
	// not attempts and so are not in Attempts.
	FeatureReviews []ExportFeatureReview `json:"feature_reviews,omitempty"`
	Events         int                   `json:"events"`
	Artifacts      []ExportArtifact      `json:"artifacts"`
	// Unresolved lists what was still uncertain when the run was exported, so
	// an operator reading only the export does not take silence for success.
	Unresolved []string `json:"unresolved"`
}

type ExportTask struct {
	ID       string `json:"id"`
	Ordinal  int    `json:"ordinal"`
	Accepted string `json:"accepted_attempt_id,omitempty"`
}

type ExportAttempt struct {
	ID             string `json:"id"`
	TaskID         string `json:"task_id"`
	Ordinal        int    `json:"ordinal"`
	Implementation string `json:"implementation"`
	Check          string `json:"check"`
	Review         string `json:"review"`
}

type ExportFeatureReview struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	BaseHash   string `json:"base_hash"`
	TreeHash   string `json:"tree_hash"`
	PatchHash  string `json:"patch_hash"`
	ResultHash string `json:"result_hash,omitempty"`
	ReasonHash string `json:"reason_hash,omitempty"`
}

type ExportEffect struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	State     string `json:"state"`
	AttemptID string `json:"attempt_id,omitempty"`
}

type ExportArtifact struct {
	Hash  string   `json:"hash"`
	Size  int64    `json:"size"`
	Roles []string `json:"roles"`
}
