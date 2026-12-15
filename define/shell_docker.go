package define

// ShellDockerPort Docker 容器已发布端口映射
type ShellDockerPort struct {
	HostIP        string `json:"hostIp"`
	HostPort      int    `json:"hostPort"`
	ContainerPort int    `json:"containerPort"`
	Protocol      string `json:"protocol"`
}

// ShellDockerContainer Docker 容器行（只读列表 + 操作目标）
type ShellDockerContainer struct {
	ID         string            `json:"id"`   // 完整容器 ID
	Name       string            `json:"name"` // 去掉前导斜杠
	Image      string            `json:"image"`
	ImageID    string            `json:"imageId"`
	State      string            `json:"state"` // running/exited/created/paused/restarting/dead
	Health     string            `json:"health,omitempty"`
	Project    string            `json:"project,omitempty"`
	WorkDir    string            `json:"workDir,omitempty"`
	CPUPercent float64           `json:"cpuPercent"`
	MemUsage   string            `json:"memUsage"`   // 原文，如 353.6MiB
	MemBytes   uint64            `json:"memBytes"`   // 近似字节，仅排序
	MemPercent float64           `json:"memPercent"` // 0..100，失败为 -1
	Ports      []ShellDockerPort `json:"ports"`      // 仅已发布端口
	UptimeSec  int64             `json:"uptimeSec"`  // 非运行态为 0
}

// ShellDockerContainers 容器列表查询结果
type ShellDockerContainers struct {
	MachineName  string                 `json:"machineName"`
	Available    bool                   `json:"available"`
	AvailableVer string                 `json:"availableVer,omitempty"` // docker server 版本
	RunningCount int                    `json:"runningCount"`
	TotalCount   int                    `json:"totalCount"`
	Containers   []ShellDockerContainer `json:"containers"`
	Warning      string                 `json:"warning,omitempty"`
	Error        string                 `json:"error,omitempty"`
	UpdatedAt    int64                  `json:"updatedAt"`
}

// ShellDockerImage 本地镜像行
type ShellDockerImage struct {
	ID          string   `json:"id"`
	Repository  string   `json:"repository"`
	Tag         string   `json:"tag"`
	Size        string   `json:"size"`      // Docker 原文，如 1.2GB
	SizeBytes   uint64   `json:"sizeBytes"` // 近似值，仅排序
	CreatedText string   `json:"createdText"`
	InUse       bool     `json:"inUse"`
	Containers  []string `json:"containers"` // 使用该镜像的容器名
}

// ShellDockerImages 镜像列表查询结果
type ShellDockerImages struct {
	MachineName string             `json:"machineName"`
	Available   bool               `json:"available"`
	TotalCount  int                `json:"totalCount"`
	Images      []ShellDockerImage `json:"images"`
	Warning     string             `json:"warning,omitempty"`
	Error       string             `json:"error,omitempty"`
	UpdatedAt   int64              `json:"updatedAt"`
}

// ShellDockerDiskRow docker system df 行
type ShellDockerDiskRow struct {
	Type         string `json:"type"` // images/containers/volumes/buildCache
	TypeLabel    string `json:"typeLabel"`
	TotalCount   int    `json:"totalCount"`
	ActiveCount  int    `json:"activeCount"`
	Size         string `json:"size"`
	SizeBytes    uint64 `json:"sizeBytes"`
	Reclaimable  string `json:"reclaimable"`
	ReclaimBytes uint64 `json:"reclaimBytes"`
}

// ShellDockerDiskUsage 磁盘占用查询结果
type ShellDockerDiskUsage struct {
	MachineName string               `json:"machineName"`
	Available   bool                 `json:"available"`
	Rows        []ShellDockerDiskRow `json:"rows"`
	Warning     string               `json:"warning,omitempty"`
	Error       string               `json:"error,omitempty"`
	UpdatedAt   int64                `json:"updatedAt"`
}

// ShellDockerLogOptions 容器日志参数
type ShellDockerLogOptions struct {
	Tail       int  `json:"tail"`
	Timestamps bool `json:"timestamps"`
	Follow     bool `json:"follow"`
}
