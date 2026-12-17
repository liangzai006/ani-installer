package webinstaller

import (
	"context"
	"fmt"
	"io"
	"slices"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	anigpu "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/gpu"
	aniobservability "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/ani/observability"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/bootstrap/os"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/cache"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/connector"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/logger"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/module"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/pipeline"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/core/task"
	kkube "github.com/kubesphere/kubekey/v3/cmd/kk/pkg/kubernetes"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/network"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/plugins/storage"
	"github.com/sirupsen/logrus"
)

// Only the removal of the locked target may account for a topology difference.
func (s *deleteState) check(c *scaleCluster, cfg, after *Config, allowMissing bool) (*scaleClusterNode, int, string) {
	if c.UID != s.ClusterUID {
		return nil, 0, "delete_identity"
	}
	spec := &cfg.Cluster.Spec
	if !hasRole(spec, s.Node, "worker") || scaleMaster(spec, s.Node) || hasRole(spec, s.Node, "etcd") || hasRole(spec, s.Node, "registry") {
		return nil, 0, "delete_role_forbidden"
	}
	var target *scaleClusterNode
	remaining := 0
	for i := range c.Nodes {
		n := &c.Nodes[i]
		if n.Name == s.Node {
			target = n
			if len(n.Roles) != 1 || n.Roles[0] != "worker" {
				return nil, 0, "delete_role_forbidden"
			}
			if s.NodeUID != "" && n.uid != s.NodeUID {
				return nil, 0, "delete_inventory"
			}
		} else if n.Ready && !n.Unschedulable && slices.Contains(n.Roles, "worker") {
			remaining++
		}
	}
	if c.Ceph.automatic {
		return nil, 0, "delete_ceph_in_use"
	}
	if target != nil && target.HasCephMon {
		return nil, 0, "delete_ceph_mon"
	}
	if s.ID != "" {
		if s.HasCeph && (!c.Ceph.Enabled || c.Ceph.FSID != s.CephFSID) {
			return nil, 0, "delete_ceph_unhealthy"
		}
		// A new storage declaration after preview or after removal invalidates the lock.
		if (!s.HasCeph || s.completedSteps()["R05"]) && len(cephPaths(c.Ceph.Nodes, s.Node)) > 0 {
			return nil, 0, "delete_ceph_unhealthy"
		}
	}
	expected := cfg
	if target == nil {
		if !allowMissing {
			return nil, 0, "delete_inventory"
		}
		expected = after
	}
	if c.matches(expected, s.ClusterUID) != nil {
		return nil, 0, "delete_inventory"
	}
	if remaining < 1 {
		return nil, 0, "delete_last_worker"
	}
	return target, remaining, ""
}

type deleteJob struct {
	deleteStore
	state              *deleteState
	cfg, after         *Config
	removed, committed bool
	events             *eventBuffer
	rt                 *common.KubeRuntime
	p                  pipeline.Pipeline
	redact             *redactor
}

func (j *deleteJob) persist() error {
	if err := j.save(j.state); err != nil {
		return err
	}
	j.events.publish("snapshot", j.state.snapshot())
	return nil
}

func (j *deleteJob) run(ctx context.Context) (err error) {
	executionLock.Lock()
	defer executionLock.Unlock()
	s := j.state
	defer func() {
		if err == nil {
			return
		}
		s.Interrupt()
		s.Status = Failed
		if ctx.Err() != nil {
			s.Error = &StateError{Code: "interrupted"}
		} else if s.Error == nil || s.Error.Code == "interrupted" {
			s.Error = &StateError{Code: "delete_failed"}
		}
		if e := j.persist(); e != nil {
			err = e
		}
	}()
	args := common.Argument{FilePath: j.path(s.ID, "request.yaml"), NodeName: s.Node, SkipConfirmCheck: true,
		DownloadCommand: func(string, string) string { return "false" }}
	j.rt, err = common.NewKubeRuntime(common.File, args)
	if err != nil {
		return err
	}
	if l, ok := logger.Log.FieldLogger.(*logrus.Logger); ok {
		l.ReplaceHooks(make(logrus.LevelHooks))
		l.SetOutput(io.Discard)
	}
	for _, h := range j.rt.GetAllHosts() {
		defer j.rt.GetConnector().Close(h)
	}
	j.redact = newRedactor(j.cfg)
	j.redact.add(j.work)
	for _, h := range j.rt.Cluster.Hosts {
		j.redact.add(h.PrivateKeyPath)
	}
	j.p = pipeline.Pipeline{Name: "DeleteNode", Runtime: j.rt, SkipPrintLogo: true}
	if err = j.p.Init(); err != nil {
		return err
	}
	j.p.PipelineCache.Set("dstNode", s.Node)
	s.CephRemovalInfo.Cache(j.p.PipelineCache)
	defer j.p.PipelineCache.Clean()

	for _, stage := range s.Stages {
		if stage.Status == Succeeded {
			continue
		}
		if err = ctx.Err(); err != nil {
			return err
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
			if err = j.step(ctx, stage.Number, step.ID); err != nil {
				return err
			}
		}
		if err = s.EndStage(stage.Number, false); err != nil {
			return err
		}
		if stage.Number == 4 {
			s.Status = Succeeded
		}
		if err = j.persist(); err != nil {
			return err
		}
	}
	return nil
}

func (j *deleteJob) step(ctx context.Context, stage int, id string) error {
	s := j.state
	if err := s.BeginStep(stage, id); err != nil {
		return err
	}
	if err := j.persist(); err != nil {
		return err
	}
	nodes := map[string]string{}
	skip := (id == "R02" || id == "R06") && j.removed || (id == "R04" || id == "R05") && !s.HasCeph
	var runErr error
	if !skip {
		runErr = j.execute(ctx, stage, id, nodes)
	}
	if err := s.EndStep(stage, id, skip, "", nodes, runErr != nil); err != nil {
		return err
	}
	if err := j.persist(); err != nil {
		return err
	}
	return runErr
}

func (j *deleteJob) refresh(ctx context.Context) error {
	c, err := j.observe(ctx, j.cfg)
	if err != nil {
		return fmt.Errorf("无法读取集群状态")
	}
	n, _, code := j.state.check(c, j.cfg, j.after, j.state.locked())
	if code != "" {
		return fmt.Errorf("节点安全检查未通过 (%s)", code)
	}
	j.removed = n == nil
	return nil
}

func (j *deleteJob) execute(ctx context.Context, stage int, id string, nodes map[string]string) (err error) {
	s := j.state
	f, err := openStepLog(j.path(s.ID, "logs"), stage, s.logStep(id))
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
	restore := captureModuleLogs(func(line string) { fmt.Fprintln(out, line) })
	j.rt.InstallOutput = out
	defer func() {
		if err != nil {
			fmt.Fprintln(out, err)
		}
		restore()
		out.finish()
		j.rt.InstallOutput = nil
		if err == nil {
			err = logErr
		}
	}()
	fmt.Fprintf(out, "%s · %s\n", id, s.Node)
	switch id {
	case "R01":
		if err = j.refresh(ctx); err != nil {
			return err
		}
		fmt.Fprintln(out, "集群身份、节点角色、存储和剩余 Worker 检查通过")
		return j.probe(ctx, out, nodes)
	case "R02":
		return j.native(&kkube.CompareConfigAndClusterInfoModule{}, nodes)
	case "R03":
		return j.native(&network.KCNRemovePreflightModule{}, nodes)
	case "R04":
		return j.native(&storage.CephRemovePreflightModule{}, nodes)
	case "R05":
		if err = j.refresh(ctx); err != nil {
			return err
		}
		return j.native(&storage.CephRemoveModule{Ctx: ctx}, nodes)
	case "R06":
		if err = j.refresh(ctx); err != nil {
			return err
		}
		if j.removed {
			fmt.Fprintln(out, "节点已移出，跳过驱逐")
			return nil
		}
		return j.native(&kkube.DeleteKubeNodeModule{}, nodes)
	case "R07":
		return j.native(&network.KCNReconcileModule{RemoveNode: true}, nodes)
	case "R08":
		return j.native(&anigpu.Module{Reconcile: true, RemoveNode: true}, nodes)
	case "R09":
		return j.native(&aniobservability.Module{Reconcile: true}, nodes)
	case "R10":
		if err = j.refresh(ctx); err != nil {
			return err
		}
		if !j.removed {
			return fmt.Errorf("目标节点仍在集群中，已阻止系统清理和基线更新")
		}
		if j.committed {
			fmt.Fprintln(out, "基线已更新")
			return nil
		}
		if s.SkipNodeCleanup {
			fmt.Fprintln(out, "按请求跳过节点侧清理")
		} else {
			if err = j.native(&os.ClearNodeOSModule{}, nodes); err != nil {
				return err
			}
			if s.HasCeph {
				if err = ctx.Err(); err != nil {
					return err
				}
				if err = j.native(&storage.CephCleanNodeDisksModule{FSID: s.CephFSID, Devices: s.CephDevices}, nodes); err != nil {
					return err
				}
			}
		}
		if err = j.scaleStore.commit(&scaleState{FromDraft: s.FromDraft}, j.after); err != nil {
			return err
		}
		fmt.Fprintln(out, "已从基线主机和角色列表中移除目标节点")
		return nil
	}
	return fmt.Errorf("unknown step %s", id)
}

func (j *deleteJob) probe(ctx context.Context, out io.Writer, nodes map[string]string) error {
	master := j.rt.GetHostsByRole(common.Master)[0].GetName()
	names := []string{master}
	if !j.state.SkipNodeCleanup {
		names = append(names, j.state.Node)
	}
	for _, name := range names {
		i := slices.IndexFunc(j.rt.Cluster.Hosts, func(h api.HostCfg) bool { return h.Name == name })
		if i < 0 {
			return ErrTopologyChanged
		}
		nodes[name] = "failed"
		r, closeProbe, err := connectProbe(ctx, j.rt.Cluster.Hosts[i])
		if err != nil {
			return fmt.Errorf("%s SSH 连接失败", name)
		}
		_, err = r.SudoCmd("true", false)
		closeProbe()
		if err != nil {
			return fmt.Errorf("%s SSH 或 sudo 检查失败", name)
		}
		nodes[name] = "success"
		fmt.Fprintf(out, "%s 连通性检查通过\n", name)
	}
	return nil
}

func (j *deleteJob) native(m module.Module, nodes map[string]string) error {
	mc := cache.NewCache()
	defer mc.Clean()
	m.Default(j.rt, j.p.PipelineCache, mc)
	m.AutoAssert()
	m.Init()
	// R02 can populate dstNode. Never run a destructive task with a different target.
	if target, ok := j.p.PipelineCache.GetMustString("dstNode"); !ok || target != j.state.Node {
		return ErrTopologyChanged
	}
	switch m.(type) {
	case *os.ClearNodeOSModule, *storage.CephCleanNodeDisksModule:
		tasks := m.(interface{ GetTasks() []task.Interface }).GetTasks()
		if len(tasks) == 0 && len(j.state.CephDevices) > 0 {
			return ErrTopologyChanged
		}
		for _, t := range tasks {
			remote, ok := t.(*task.RemoteTask)
			if !ok {
				return ErrTopologyChanged
			}
			remote.Hosts = slices.DeleteFunc(slices.Clone(remote.Hosts), func(h connector.Host) bool { return h.GetName() != j.state.Node })
			if len(remote.Hosts) != 1 {
				return ErrTopologyChanged
			}
		}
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
