package agentd

import "time"

// ContainerPath is the provider's route that runs the molo-agent container
// from its own fixed spec; the server only switches it on and off.
const ContainerPath = "/molo/v1/agent"

// ContainerSpec is everything the server may say: the daemon's secret.
type ContainerSpec struct {
	Secret string `json:"secret"`
}

// ContainerState is the molo-agent container as the provider sees it.
type ContainerState struct {
	Exists    bool       `json:"exists"`
	Running   bool       `json:"running"`
	Status    string     `json:"status,omitempty" doc:"Docker's state: created, running, exited…"`
	Image     string     `json:"image,omitempty"`
	ImageID   string     `json:"imageId,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	ExitCode  int        `json:"exitCode,omitempty"`
	OOMKilled bool       `json:"oomKilled,omitempty"`
	Error     string     `json:"error,omitempty"`
	MemoryMB  int        `json:"memoryMb,omitempty"`
}
