package protocol

const PortForwardSession = "port_forward"
const PortForwardChunkSize = 32 << 10

type PortForwardFrame struct {
	Kind  string `json:"kind"`
	Host  string `json:"host,omitempty"` // defaults to 127.0.0.1
	Port  uint16 `json:"port,omitempty"`
	Data  []byte `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

// PortForwardRule represents a persistent per-device port forwarding rule.
type PortForwardRule struct {
	ID                 int64    `json:"id"`
	DeviceID           int64    `json:"device_id"`
	Name               string   `json:"name"`
	LocalPort          int      `json:"local_port"`
	RemoteHost         string   `json:"remote_host"`
	RemotePort         int      `json:"remote_port"`
	Active             bool     `json:"active"`
	ActivatedForAdmin  bool     `json:"activated_for_admin"`
	ActivatedByGroups  []string `json:"activated_by_groups,omitempty"`
	ActivatedByDevices []int64  `json:"activated_by_devices,omitempty"`
	CreatedBy          string   `json:"created_by,omitempty"`
	UpdatedAt          string   `json:"updated_at,omitempty"`
}
