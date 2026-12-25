package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const (
	KindSysinfo  = "sysinfo"
	KindShell    = "shell"
	KindFSList   = "fs.list"
	KindFSRead   = "fs.read"
	KindFSWrite  = "fs.write"
	KindFSRename = "fs.rename"
	KindFSDelete = "fs.delete"
	KindFSMkdir  = "fs.mkdir"
	KindProcList = "proc.list"
	KindProcKill = "proc.kill"
	KindScreen   = "screen.capture"
	KindUpdate   = "self.update"
)

type Command struct {
	ID   string          `json:"id"`
	Kind string          `json:"kind"`
	Args json.RawMessage `json:"args,omitempty"`
}

type Result struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func NewCommand(kind string, args any) Command {
	c := Command{ID: NewID(), Kind: kind}
	if args != nil {
		if raw, err := json.Marshal(args); err == nil {
			c.Args = raw
		}
	}
	return c
}

func ArgsOf[T any](c Command) (T, error) {
	var v T
	if len(c.Args) == 0 {
		return v, nil
	}
	err := json.Unmarshal(c.Args, &v)
	return v, err
}

func OK(id string, v any) Result {
	r := Result{ID: id}
	if v != nil {
		if raw, err := json.Marshal(v); err == nil {
			r.Result = raw
		}
	}
	return r
}

func Fail(id string, err error) Result {
	return Result{ID: id, Error: err.Error()}
}

func Decode[T any](r Result) (T, error) {
	var v T
	if r.Error != "" {
		return v, errors.New(r.Error)
	}
	if len(r.Result) == 0 {
		return v, nil
	}
	err := json.Unmarshal(r.Result, &v)
	return v, err
}

type SysInfo struct {
	Host     string `json:"host"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	CPUs     int    `json:"cpus"`
	Username string `json:"username"`
	Home     string `json:"home"`
	MemoryMB uint64 `json:"memory_mb"`
	Uptime   uint64 `json:"uptime_s"`
	IP       string `json:"ip"`
	Version  string `json:"version"`
}

type ShellArgs struct {
	Command string `json:"command"`
	Timeout int    `json:"timeout,omitempty"`
}

type ShellResult struct {
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Exit   int    `json:"exit"`
}

type PathArgs struct {
	Path string `json:"path"`
}

type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	Mode    string `json:"mode"`
	ModTime int64  `json:"mod_time"`
}

type ListResult struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
}

type ReadArgs struct {
	Path string `json:"path"`
	Max  int64  `json:"max,omitempty"`
}

type ReadResult struct {
	Path      string `json:"path"`
	Data      []byte `json:"data"`
	Truncated bool   `json:"truncated"`
}

type WriteArgs struct {
	Path string `json:"path"`
	Data []byte `json:"data"`
	Mode uint32 `json:"mode,omitempty"`
}

type RenameArgs struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type Process struct {
	PID     int32   `json:"pid"`
	Name    string  `json:"name"`
	CPU     float64 `json:"cpu"`
	Mem     float32 `json:"mem"`
	User    string  `json:"user"`
	Command string  `json:"command"`
}

type ProcessList struct {
	Processes []Process `json:"processes"`
}

type KillArgs struct {
	PID int32 `json:"pid"`
}

type ScreenResult struct {
	PNG    []byte `json:"png"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type UpdateArgs struct {
	URL string `json:"url,omitempty"`
}

type UpdateResult struct {
	Version string `json:"version"`
	Applied bool   `json:"applied"`
	Restart bool   `json:"restart"`
}
