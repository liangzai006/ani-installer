package webui

import (
	"fmt"
	"io"
	"regexp"
	"strings"
)

type Stage struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	State       string `json:"state"`
}

func installStages(options InstallOptions) []Stage {
	stages := []Stage{
		{ID: "config", Title: "配置准备", Description: "收集节点信息，初始化配置", State: "pending"},
		{ID: "environment", Title: "环境准备", Description: "初始化节点、安装依赖", State: "pending"},
		{ID: "registry", Title: "初始化仓库", Description: "初始化私有仓库", State: "pending"},
		{ID: "images", Title: "推送镜像", Description: "推送离线镜像到私有仓库", State: "pending"},
		{ID: "cluster", Title: "安装集群", Description: "创建 Kubernetes、加入节点", State: "pending"},
		{ID: "network-storage", Title: "网络与存储", Description: "安装网络和存储", State: "pending"},
		{ID: "components", Title: "基础组件与业务服务", Description: "安装基础组件和业务服务", State: "pending"},
		{ID: "finish", Title: "安装收尾", Description: "执行安装收尾，保存结果", State: "pending"},
	}
	if !options.InitializeRegistry {
		stages[2].Description = "使用已有私有仓库"
	}
	return stages
}

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)
var moduleBracket = regexp.MustCompile(`\[([A-Za-z0-9_:-]+(?:\s+Phase:[A-Za-z0-9_-]+)?)\]`)

// parseModuleFromLog extracts native KK module markers ("[ModuleName] ...") or
// pipeline completion lines without modifying KK's core pipeline package.
func parseModuleFromLog(line string) string {
	clean := ansiEscape.ReplaceAllString(line, "")
	if strings.Contains(clean, "Pipeline[CreateClusterPipeline] execute successfully") {
		return "CustomScriptsModule Phase:PostInstall"
	}
	for _, match := range moduleBracket.FindAllStringSubmatch(clean, -1) {
		name := match[1]
		switch name {
		case "RegistryPackageModule",
			"InitRegistryModule",
			"InstallRegistryModule",
			"GreetingsModule",
			"CephPreflightModule",
			"KCNPreflightModule",
			"NodePreCheckModule",
			"UnArchiveModule",
			"RepositoryModule",
			"ConfigureOSModule",
			"InstallContainerModule",
			"ETCDPreCheckModule",
			"CertsModule",
			"InstallKubeBinariesModule",
			"DeployNetworkPluginModule",
			"ANICertificateModule",
			"CustomScriptsModule Phase:PostInstall":
			return name
		}
	}
	return ""
}

// Progress follows the existing module boundaries from native KK log output.
func (m *taskManager) reportModule(t *Task, pipeline, name string, output io.Writer) {
	if t.Operation != "install" {
		return
	}
	var stage string
	switch pipeline {
	case "InitDependenciesPipeline":
		stage = "environment"
	case "InitRegistryPipeline":
		stage = "registry"
	case "CreateClusterPipeline":
		switch name {
		case "GreetingsModule", "CephPreflightModule", "KCNPreflightModule", "NodePreCheckModule", "UnArchiveModule", "RepositoryModule", "ConfigureOSModule":
			stage = "environment"
		case "InstallContainerModule", "ETCDPreCheckModule", "CertsModule", "InstallKubeBinariesModule":
			stage = "cluster"
		case "DeployNetworkPluginModule":
			stage = "network-storage"
		case "ANICertificateModule":
			stage = "components"
		case "CustomScriptsModule Phase:PostInstall":
			stage = "finish"
		default:
			return
		}
	default:
		return
	}
	m.advanceStage(t, stage, output)
}

func (m *taskManager) advanceStage(t *Task, id string, output io.Writer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range t.Stages {
		if t.Stages[i].ID != id || t.Stages[i].State != "pending" {
			continue
		}
		for j := 0; j < i; j++ {
			t.Stages[j].State = "succeeded"
		}
		t.Stages[i].State = "running"
		fmt.Fprintf(output, "\n=== %s ===\n", t.Stages[i].Title)
		if err := m.persist(t); err != nil {
			fmt.Fprintln(output, "保存安装进度失败：", err)
		}
		return
	}
}
