package webinstaller

import (
	"context"
	"fmt"
	"io"
	"net"
	stdos "os"
	"path/filepath"
	"slices"
	"strings"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	anigpu "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/gpu"
	aniharbor "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/harbor"
	animetricsserver "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/metricsserver"
	aniobservability "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/observability"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/artifact"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/binaries"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/os"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/precheck"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/registry"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/certs"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/prepare"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/etcd"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/files"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/filesystem"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/images"
	kkube "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/loadbalancer"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/network"
	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/util/validation"
)

type scaleNode struct {
	api.HostCfg
	Roles      []string `json:"roles"`
	InheritSSH bool     `json:"inheritSSH"`
}
type scaleRequest struct {
	UID      string                `json:"clusterUID"`
	Nodes    []scaleNode           `json:"nodes"`
	Ceph     []api.CephStorageNode `json:"cephAdditions"`
	Artifact string                `json:"artifact"`
}

func (n scaleNode) resolve(first api.HostCfg) api.HostCfg {
	h := n.HostCfg
	if n.InheritSSH {
		if h.User == "" {
			h.User = first.User
		}
		if h.Port == 0 {
			h.Port = first.Port
		}
		if h.Password == "" && h.PrivateKey == "" && h.PrivateKeyPath == "" {
			h.Password, h.PrivateKey, h.PrivateKeyPath = first.Password, first.PrivateKey, first.PrivateKeyPath
		}
	}
	return h
}

// Edit the three extensible parts of the original document, leaving unrelated
// fields (including credentials and extension settings) in place.
func (d scaleStore) validateAndMerge(base *Config, c *scaleCluster, req scaleRequest, s *scaleState) (*Config, error) {
	if err := c.matches(base, req.UID); err != nil {
		return nil, err
	}
	installed, err := ReadState(d.work)
	if err != nil || installed != nil && installed.Config.ClusterUID != "" && installed.Config.ClusterUID != c.UID {
		return nil, invalidField("clusterUID", "scale_identity")
	}
	spec := &base.Cluster.Spec
	hosts := api.SetDefaultHostsCfg(spec)
	diff := &s.Diff
	diff.Existing = len(c.Nodes)
	diff.Added = []string{}
	names, ips, members := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, h := range hosts {
		names[h.Name] = true
		ips[net.ParseIP(h.Address).String()], ips[net.ParseIP(h.InternalAddress).String()] = true, true
		members[h.Name] = scaleMember(spec, h.Name)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(base.YAML, &doc); err != nil {
		return nil, invalidField("yaml", "invalid_yaml")
	}
	root := mappingField(doc.Content[0], "spec")
	hostList, groups := mappingField(root, "hosts"), mappingField(root, "roleGroups")
	etcdCount := c.EtcdCount
	for i, n := range req.Nodes {
		path := fmt.Sprintf("nodes[%d]", i)
		h := n.resolve(hosts[0])
		if h.InternalAddress == "" {
			h.InternalAddress = h.Address
		}
		if len(validation.IsDNS1123Subdomain(h.Name)) > 0 || names[h.Name] {
			return nil, invalidField(path+".name", "scale_duplicate")
		}
		ip, internal := net.ParseIP(h.Address), net.ParseIP(h.InternalAddress)
		if ip == nil || internal == nil || ips[ip.String()] || ips[internal.String()] {
			return nil, invalidField(path+".address", "scale_duplicate")
		}
		if h.Port < 0 || h.Port > 65535 || h.Password == maskedValue || h.PrivateKey == maskedValue {
			return nil, invalidField(path, "invalid_hosts")
		}
		for key, value := range h.Labels {
			if len(validation.IsQualifiedName(key)) > 0 || len(validation.IsValidLabelValue(value)) > 0 || strings.HasPrefix(key, "node-role.kubernetes.io/") {
				return nil, invalidField(path+".labels", "scale_labels")
			}
		}
		if h.GPU != "" && !slices.Contains([]string{"nvidia", "hygon", "denglin"}, h.GPU) {
			return nil, invalidField(path+".gpu", "scale_gpu")
		}
		names[h.Name], ips[ip.String()], ips[internal.String()] = true, true, true
		if len(n.Roles) == 0 || h.GPU != "" && !slices.Contains(n.Roles, "worker") && !slices.Contains(n.Roles, "control-plane") {
			return nil, invalidField(path+".roles", "scale_roles")
		}
		for k, role := range n.Roles {
			if slices.Contains(n.Roles[:k], role) {
				return nil, invalidField(path+".roles", "scale_roles")
			}
			switch role {
			case "worker":
				members[h.Name] = true
			case "control-plane":
				diff.HasNewMaster = true
				members[h.Name] = true
				if len(spec.RoleGroups["master"]) > 0 {
					role = "master"
				}
			case "etcd":
				if spec.Etcd.Type != "" && spec.Etcd.Type != api.KubeKey {
					return nil, invalidField(path+".roles", "scale_etcd_external")
				}
				diff.HasNewEtcd = true
				etcdCount++
			default:
				return nil, invalidField(path+".roles", "scale_roles")
			}
			list := yamlField(groups, role)
			list.Kind, list.Tag = yaml.SequenceNode, "!!seq"
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: h.Name})
		}
		var item yaml.Node
		if err := item.Encode(h); err != nil {
			return nil, err
		}
		hostList.Content = append(hostList.Content, &item)
		diff.Added = append(diff.Added, h.Name)
	}
	if diff.HasNewEtcd && etcdCount%2 == 0 {
		return nil, invalidField("nodes", "scale_even_etcd")
	}
	if len(req.Ceph) > 0 {
		nodes, err := c.Ceph.merge(spec.Storage.Ceph.Nodes, req.Ceph, members)
		if err != nil {
			return nil, err
		}
		s.OriginalCeph = c.Ceph.Nodes
		for _, n := range req.Ceph {
			diff.Disks += len(n.Devices)
		}
		if err = yamlField(yamlField(yamlField(root, "storage"), "ceph"), "nodes").Encode(nodes); err != nil {
			return nil, err
		}
	}
	if len(req.Nodes) == 0 && diff.Disks == 0 {
		return nil, invalidField("nodes", "scale_empty")
	}
	if len(req.Nodes) > 0 {
		if req.Artifact != "" {
			f, err := stdos.Open(req.Artifact)
			if err != nil {
				return nil, invalidField("artifact", "artifact_unavailable")
			}
			info, err := f.Stat()
			f.Close()
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				return nil, invalidField("artifact", "artifact_unavailable")
			}
			s.Config.ArtifactPath = req.Artifact
		} else {
			if !scaleRepositoryExists(d.work) {
				return nil, invalidField("artifact", "artifact_required")
			}
			for _, n := range req.Nodes {
				arch := n.Arch
				if arch == "" {
					arch = api.DefaultArch
				}
				for _, name := range []string{"kubeadm", "kubelet", "kubectl"} {
					b := files.NewKubeBinary(name, arch, c.Version, d.work, nil)
					if info, err := stdos.Stat(b.Path()); err != nil || !info.Mode().IsRegular() {
						return nil, invalidField("artifact", "artifact_required")
					}
				}
			}
		}
	}
	raw, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	return ParseConfig(raw)
}

func scaleRepositoryExists(workDir string) bool {
	info, err := stdos.Stat(filepath.Join(workDir, "repository"))
	return err == nil && info.IsDir()
}

func scaleOutModules(rt *common.KubeRuntime, s *scaleState, ctx context.Context) map[string][]module.Module {
	m := map[string][]module.Module{}
	if s.Diff.Disks > 0 {
		m["A05"] = []module.Module{&scaleCephPreflightModule{state: s}}
		m["A26"] = []module.Module{&scaleCephExpandModule{state: s, ctx: ctx}}
	}
	if len(s.Diff.Added) == 0 {
		return m
	}
	noArtifact := rt.Arg.Artifact == ""
	hasRepository := !noArtifact || scaleRepositoryExists(rt.GetWorkDir())
	m["A03"] = []module.Module{&network.KCNPreflightModule{}}
	m["A04"] = []module.Module{&precheck.NodePreCheckModule{}}
	m["A06"] = []module.Module{&kkube.StatusModule{}}
	m["A07"] = []module.Module{&artifact.UnArchiveModule{Skip: noArtifact}}
	m["A08"] = []module.Module{&os.RepositoryModule{Skip: !rt.Arg.InstallPackages || !hasRepository}}
	m["A09"] = []module.Module{&binaries.NodeBinariesModule{}}
	m["A10"] = []module.Module{&os.ConfigureOSModule{Skip: rt.Cluster.System.SkipConfigureOS}}
	m["A11"] = []module.Module{&registry.RegistryCertsModule{Skip: len(rt.GetHostsByRole(common.Registry)) == 0}}
	m["A12"] = []module.Module{&container.InstallContainerModule{}, &container.InstallCriDockerdModule{Skip: rt.Cluster.Kubernetes.ContainerManager != "docker"}}
	m["A13"] = []module.Module{&images.PullModule{}}
	if s.Diff.HasNewMaster && rt.Cluster.ControlPlaneEndpoint.IsInternalLBEnabledVip() {
		m["A14"] = []module.Module{&loadbalancer.KubevipModule{}}
		m["A15"] = []module.Module{&kkube.RestartKubeletModule{}}
	}
	if s.Diff.HasNewMaster || s.Diff.HasNewEtcd {
		skip := rt.Cluster.Etcd.Type != api.KubeKey
		m["A16"] = []module.Module{&etcd.PreCheckModule{Skip: skip}}
		m["A17"] = []module.Module{&etcd.CertsModule{}}
		m["A18"] = []module.Module{&etcd.InstallETCDBinaryModule{Skip: skip}}
		m["A19"] = []module.Module{&etcd.ConfigureModule{Skip: skip}}
		m["A20"] = []module.Module{&etcd.BackupModule{Skip: skip}}
	}
	m["A24"] = []module.Module{&loadbalancer.HaproxyModule{Skip: !rt.Cluster.ControlPlaneEndpoint.IsInternalLBEnabled()}}
	m["A21"] = []module.Module{&kkube.InstallKubeBinariesModule{}}
	m["A22"] = []module.Module{&kkube.JoinNodesModule{}}
	m["A23"] = []module.Module{&network.KCNReconcileModule{}}
	m["A25"] = []module.Module{&kkube.ConfigureKubernetesModule{}}
	m["A27"] = []module.Module{&anigpu.Module{Reconcile: true}}
	m["A28"] = []module.Module{&aniobservability.Module{Reconcile: true}}
	m["A29"] = []module.Module{&animetricsserver.ReconcileModule{Skip: animetricsserver.SkipMetricsNodeReconcile(rt.Cluster)}}
	m["A30"] = []module.Module{&aniharbor.ReconcileModule{}}
	m["A31"] = []module.Module{&filesystem.ChownModule{}}
	m["A32"] = []module.Module{&certs.AutoRenewCertsModule{Skip: !rt.Cluster.Kubernetes.EnableAutoRenewCerts()}}
	return m
}

type scaleJob struct {
	scaleStore
	state  *scaleState
	cfg    *Config
	events *eventBuffer
	rt     *common.KubeRuntime
	p      pipeline.Pipeline
	redact *redactor
}

func (j *scaleJob) persist() error {
	if err := j.save(j.state); err != nil {
		return err
	}
	j.events.publish("snapshot", j.state.snapshot())
	return nil
}

func (j *scaleJob) run(ctx context.Context, live *scaleCluster) (err error) {
	executionLock.Lock()
	defer executionLock.Unlock()
	s := j.state
	defer func() {
		if err != nil {
			s.Interrupt()
			if ctx.Err() != nil {
				s.Error = &StateError{Code: "interrupted"}
			} else if s.Error == nil || s.Error.Code == "interrupted" {
				s.Error = &StateError{Code: "scale_failed"}
			}
			s.Status = Failed
			if e := j.persist(); e != nil {
				err = e
			}
		}
	}()
	args := common.Argument{FilePath: j.path(s.ID, "request.yaml"), Artifact: s.Config.ArtifactPath, InstallPackages: true, SkipConfirmCheck: true, DownloadCommand: func(string, string) string { return "false" }}
	j.rt, err = common.NewKubeRuntime(common.File, args)
	if err != nil {
		return err
	}
	if l, ok := logger.Log.FieldLogger.(*logrus.Logger); ok {
		l.ReplaceHooks(make(logrus.LevelHooks))
		l.SetOutput(io.Discard)
	}
	for _, host := range j.rt.GetAllHosts() {
		defer j.rt.GetConnector().Close(host)
	}
	j.redact = newRedactor(j.cfg)
	for _, h := range j.rt.Cluster.Hosts {
		j.redact.add(h.PrivateKeyPath)
	}
	j.p = pipeline.Pipeline{Name: "ScaleOut", Runtime: j.rt, SkipPrintLogo: true}
	if err = j.p.Init(); err != nil {
		return err
	}
	defer j.p.PipelineCache.Clean()
	plan := scaleOutModules(j.rt, s, ctx)
	done := s.completedSteps()
	if done["A06"] && len(s.Diff.Added) > 0 {
		err = Hydrate(ctx, HydrateOptions{Runtime: j.rt, PipelineCache: j.p.PipelineCache, ClusterStatus: true, Observation: live.observation, Binaries: done["A09"] && !done["A25"]})
		if err != nil {
			return err
		}
		if !done["A22"] {
			// Refresh join credentials only for hosts which still need to join.
			for _, host := range j.rt.GetHostsByRole(common.K8s) {
				if _, joined := live.observation.NodesInfo[host.GetName()]; !joined {
					plan["A22"] = append([]module.Module{&kkube.StatusModule{}}, plan["A22"]...)
					break
				}
			}
		}
		if done["A16"] && !done["A19"] && len(plan["A16"]) > 0 && !plan["A16"][0].IsSkip() {
			// Rebuild only the transient etcd membership cache.
			if err = j.native(plan["A16"][0], map[string]string{}); err != nil {
				return err
			}
			if done["A18"] {
				addr := new(etcd.GenerateAccessAddress)
				addr.Init(nil, j.p.PipelineCache)
				addr.AutoAssert(j.rt)
				if err = addr.Execute(j.rt); err != nil {
					return err
				}
			}
		}
	}
	for _, stage := range s.Stages {
		if stage.Status == Succeeded {
			continue
		}
		if err = s.BeginStage(stage.Number); err != nil {
			return err
		}
		if err = j.persist(); err != nil {
			return err
		}
		for _, step := range stage.Steps {
			if step.Status == Succeeded {
				continue
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = j.step(ctx, stage.Number, step.ID, plan[step.ID]); err != nil {
				return err
			}
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if stage.Number == 5 {
			if err = j.commit(s, j.cfg); err != nil {
				return err
			}
		}
		if err = s.EndStage(stage.Number, false); err != nil {
			return err
		}
		if stage.Number == 5 {
			s.Status = Succeeded
		}
		if err = j.persist(); err != nil {
			return err
		}
	}
	return nil
}

func (j *scaleJob) step(ctx context.Context, stage int, id string, mods []module.Module) error {
	s := j.state
	if err := s.BeginStep(stage, id); err != nil {
		return err
	}
	if err := j.persist(); err != nil {
		return err
	}
	mods = slices.DeleteFunc(mods, func(m module.Module) bool { return m.IsSkip() })
	skip := len(mods) == 0 && id != "A02" && id != "A25" && (id != "A01" || len(s.Diff.Added) == 0)
	nodes := map[string]string{}
	var runErr error
	if !skip {
		j.events.publish("module.started", Event{Stage: stage, Step: id, Status: string(Running)})
		runErr = j.execute(ctx, stage, id, mods, nodes)
	}
	if err := s.EndStep(stage, id, skip, "", nodes, runErr != nil); err != nil {
		return err
	}
	for name, status := range nodes {
		j.events.publish("node.result", map[string]any{"stage": stage, "step": id, "node": name, "status": status})
	}
	_, step, _ := s.findStep(stage, id)
	j.events.publish("module.finished", Event{Stage: stage, Step: id, Status: string(step.Status)})
	if err := j.persist(); err != nil {
		return err
	}
	return runErr
}

func (j *scaleJob) execute(ctx context.Context, stage int, id string, mods []module.Module, nodes map[string]string) (err error) {
	f, err := openStepLog(j.path(j.state.ID, "logs"), stage, id)
	if err != nil {
		return err
	}
	defer f.Close()
	var logErr error
	out := &stepLogWriter{publish: func(line string) {
		line = j.redact.line(line)
		if logErr == nil {
			_, logErr = fmt.Fprintln(f, line)
		}
		j.events.publish("log", Event{Stage: stage, Step: id, Line: line})
	}}
	write := func(line string) { fmt.Fprintln(out, line) }
	restore := captureModuleLogs(write)
	j.rt.InstallOutput = out
	defer func() {
		if err != nil {
			write(err.Error())
		}
		restore()
		out.finish()
		j.rt.InstallOutput = nil
		if err == nil {
			err = logErr
		}
	}()
	if id == "A02" {
		write("集群身份及增量配置校验通过")
	}
	if id == "A01" || id == "A02" {
		return j.check(ctx, stage, nodes, write)
	}
	for _, m := range mods {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = j.native(m, nodes); err != nil {
			return err
		}
	}
	if id == "A25" {
		write("等待集群节点、CoreDNS 和网络组件就绪")
		return ClusterReadiness(ctx, j.rt)
	}
	return nil
}

func (j *scaleJob) check(ctx context.Context, stage int, nodes map[string]string, write func(string)) error {
	failed := false
	add := func(name, check, level, evidence, remedy string) {
		write(fmt.Sprintf("[%s] %s %s %s %s", level, name, check, evidence, remedy))
		if level == "Error" {
			failed = true
			nodes[name] = "failed"
		}
	}
	for _, h := range j.rt.Cluster.Hosts {
		if !slices.Contains(j.state.Diff.Added, h.Name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		nodes[h.Name] = "success"
		checkNode(ctx, stage, h, j.rt.Cluster, installRequest{}, nil, add)
		if stage != 2 || h.GPU == "" || nodes[h.Name] == "failed" {
			continue
		}
		driver := map[string]struct{ cmd, fix string }{
			"nvidia":  {"command -v nvidia-smi", "请先安装 NVIDIA 驱动"},
			"hygon":   {"test -x /opt/hyhal/bin/hy-smi", "请先安装 HYHAL 和海光驱动"},
			"denglin": {"test -x /usr/local/bin/dl-modprobe", "请先安装登临驱动"},
		}[h.GPU]
		if _, err := probeNodeCommand(ctx, h, nil, driver.cmd); err != nil {
			add(h.Name, h.GPU, "Error", "未检测到驱动工具", driver.fix)
		} else {
			add(h.Name, h.GPU, "Info", "已检测到驱动工具", "")
		}
	}
	if failed {
		return fmt.Errorf("node preflight failed")
	}
	return nil
}

func (j *scaleJob) native(m module.Module, nodes map[string]string) error {
	mc := cache.NewCache()
	defer mc.Clean()
	m.Default(j.rt, j.p.PipelineCache, mc)
	m.AutoAssert()
	m.Init()
	switch v := m.(type) {
	case *os.RepositoryModule:
		for _, t := range v.GetTasks() {
			remote, ok := t.(*task.RemoteTask)
			if !ok {
				continue
			}
			checks := prepare.PrepareCollection{&kkube.NodeInCluster{Not: true}}
			if remote.Prepare != nil {
				checks = append(checks, remote.Prepare)
			}
			remote.Prepare = &checks
			remote.Hosts = slices.DeleteFunc(slices.Clone(remote.Hosts), func(h connector.Host) bool { return !slices.Contains(j.state.Diff.Added, h.GetName()) })
		}
	case *kkube.StatusModule:
		for _, t := range v.GetTasks() {
			t.(*task.RemoteTask).Prepare = new(common.OnlyFirstMaster)
		}
	case *kkube.RestartKubeletModule:
		// The native initializer is unexported (init), so Init leaves A15 empty.
		v.Name = "RestartKubeletModule"
		v.Tasks = []task.Interface{&task.RemoteTask{
			Name: "RestartKubelet", Desc: "Restart kubelet service", Hosts: j.rt.GetHostsByRole(common.Master),
			Prepare: new(kkube.NodeInCluster), Action: new(kkube.RestartKubelet), Retry: 5,
		}}
	}
	fillTaskDescriptions(m)
	result := j.p.RunModule(m)
	hookErr := m.CallPostHook(result)
	for name, h := range result.HostResults {
		nodes[name] = h.GetStatus().String()
	}
	if result.IsFailed() {
		return fmt.Errorf("%T failed", m)
	}
	return hookErr
}
