package protocol

type FilesFrame struct {
	MediaUpload                     bool   `json:"media_upload,omitempty"`
	ChunkSize                       int    `json:"chunk_size,omitempty"`
	SHA256                          string `json:"sha256,omitempty"`
	ReadUS                          int64  `json:"read_us,omitempty"`
	WriteUS                         int64  `json:"write_us,omitempty"`
	Op, Path, Destination, Transfer string
	Paths                           []string
	Offset, Total                   int64
	Data                            []byte
	Entries                         []FileEntry
	Done                            bool
	Error                           string
}
