package webinstaller

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"golang.org/x/sys/unix"
)

var ErrWorkDirLocked = errors.New("work directory is locked")
var ErrTopologyChanged = errors.New("locked topology or configuration changed")
var ErrArtifactUnavailable = errors.New("offline artifact metadata unavailable")
var lockMu sync.Mutex
var heldLocks = map[string]bool{}

type WorkLock struct {
	path string
	file *os.File
	once sync.Once
}

func AcquireWorkLock(workDir string) (*WorkLock, error) {
	dir, err := filepath.Abs(filepath.Join(workDir, ".kk-web"))
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "lock")
	lockMu.Lock()
	defer lockMu.Unlock()
	if heldLocks[path] {
		return nil, ErrWorkDirLocked
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		if err == unix.EWOULDBLOCK || err == unix.EAGAIN {
			return nil, ErrWorkDirLocked
		}
		return nil, err
	}
	heldLocks[path] = true
	return &WorkLock{path: path, file: f}, nil
}
func (l *WorkLock) Close() error {
	var err error
	l.once.Do(func() {
		lockMu.Lock()
		defer lockMu.Unlock()
		err = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
		if e := l.file.Close(); err == nil {
			err = e
		}
		delete(heldLocks, l.path)
	})
	return err
}

// transfer closes only the parent's descriptor; the child keeps the flock.
func (l *WorkLock) transfer() error {
	var err error
	l.once.Do(func() {
		lockMu.Lock()
		defer lockMu.Unlock()
		err = l.file.Close()
		delete(heldLocks, l.path)
	})
	return err
}

func adoptWorkLock(workDir string, fd uintptr) (*WorkLock, error) {
	path, err := filepath.Abs(filepath.Join(workDir, ".kk-web", "lock"))
	if err != nil {
		return nil, err
	}
	f := os.NewFile(fd, "workdir-lock")
	if f == nil {
		return nil, ErrWorkDirLocked
	}
	actual, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, ErrWorkDirLocked
	}
	expected, err := os.Stat(path)
	if err != nil || !os.SameFile(actual, expected) {
		f.Close()
		return nil, ErrWorkDirLocked
	}
	if err := unix.Flock(int(fd), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrWorkDirLocked
	}
	unix.CloseOnExec(int(fd))
	lockMu.Lock()
	heldLocks[path] = true
	lockMu.Unlock()
	return &WorkLock{path: path, file: f}, nil
}

type topologyNode struct {
	Name            string `json:"name"`
	Address         string `json:"address"`
	InternalAddress string `json:"internalAddress"`
	Arch            string `json:"arch"`
	GPU             string `json:"gpu"`
}
type topology struct {
	Nodes            []topologyNode           `json:"nodes"`
	Roles            map[string][]string      `json:"roles"`
	Endpoint         api.ControlPlaneEndpoint `json:"endpoint"`
	Network          api.NetworkConfig        `json:"network"`
	Registry         string                   `json:"registry"`
	StorageMode      string                   `json:"storageMode"`
	Ceph             api.CephCfg              `json:"ceph"`
	KubeVersion      string                   `json:"kubeVersion"`
	KubeType         string                   `json:"kubeType"`
	ContainerManager string                   `json:"containerManager"`
	RuntimeVersion   string                   `json:"runtimeVersion"`
	RuntimeEndpoint  string                   `json:"runtimeEndpoint"`
	ArtifactPath     string                   `json:"artifactPath"`
	ArtifactSize     int64                    `json:"artifactSize"`
}

func MakeConfigLock(cfg *Config, artifact, storageMode string) (ConfigLock, error) {
	path, err := filepath.Abs(artifact)
	if err != nil {
		return ConfigLock{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return ConfigLock{}, ErrArtifactUnavailable
	}
	spec := cfg.Cluster.Spec
	kubeVersion := spec.Kubernetes.Version
	if kubeVersion == "" {
		kubeVersion = api.DefaultKubeVersion
	}
	manager := spec.Kubernetes.ContainerManager
	if manager == "" {
		manager = api.Docker
	}
	var runtimeVersion string
	switch manager {
	case api.Docker:
		runtimeVersion = api.DefaultDockerVersion
	case api.Containerd:
		runtimeVersion = api.DefaultContainerdVersion
	}
	topo := topology{Roles: spec.RoleGroups, Endpoint: spec.ControlPlaneEndpoint, Network: spec.Network, Registry: spec.Registry.PrivateRegistry, StorageMode: storageMode, Ceph: spec.Storage.Ceph, KubeVersion: kubeVersion, KubeType: spec.Kubernetes.Type, ContainerManager: manager, RuntimeVersion: runtimeVersion, RuntimeEndpoint: spec.Kubernetes.ContainerRuntimeEndpoint, ArtifactPath: path, ArtifactSize: info.Size()}
	for _, host := range spec.Hosts {
		topo.Nodes = append(topo.Nodes, topologyNode{Name: host.Name, Address: host.Address, InternalAddress: host.InternalAddress, Arch: host.Arch, GPU: host.GPU})
	}
	b, err := json.Marshal(topo)
	if err != nil {
		return ConfigLock{}, err
	}
	sum := sha256.Sum256(b)
	return ConfigLock{SHA256: cfg.SHA256, TopologySHA256: hex.EncodeToString(sum[:]), ArtifactPath: path, ArtifactSize: info.Size()}, nil
}
func CheckConfigLock(locked ConfigLock, cfg *Config, artifact, storageMode string) error {
	current, err := MakeConfigLock(cfg, artifact, storageMode)
	if err != nil {
		return err
	}
	if locked.SHA256 != current.SHA256 || locked.TopologySHA256 != current.TopologySHA256 || locked.ArtifactPath != current.ArtifactPath || locked.ArtifactSize != current.ArtifactSize {
		return ErrTopologyChanged
	}
	return nil
}
