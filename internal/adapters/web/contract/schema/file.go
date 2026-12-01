package schema

// FileContentResponse holds the read-only content of a workspace file.
type FileContentResponse struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
	Content     string `json:"content"`
}
