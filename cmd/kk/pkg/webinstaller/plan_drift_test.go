package webinstaller

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	api "github.com/kubesphere/kubekey/v3/cmd/kk/apis/kubekey/v1alpha2"
	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/common"
)

// Native constructors and their parameters are compared in source order, not executed.
func TestNativePipelinePlanDrift(t *testing.T) {
	cases := []struct {
		file, native, factory string
		count                 int
		conditional           bool
	}{
		{"pipelines/init_dependencies.go", "NewInitDependenciesPipeline", "dependenciesModules", 6, false},
		{"pipelines/init_registry.go", "NewInitRegistryPipeline", "registryModules", 7, false},
		{"../cmd/artifact/images/push.go", "newImagesPushPipeline", "pushModules", 3, false},
		{"pipelines/create_cluster.go", "NewCreateClusterPipeline", "createModules", 80, true},
	}
	for _, tc := range cases {
		t.Run(tc.factory, func(t *testing.T) {
			native, guard := moduleExpressions(t, filepath.Join("..", tc.file), tc.native)
			actual, actualGuard := moduleExpressions(t, "plan.go", tc.factory)
			if len(native) != tc.count {
				t.Fatalf("native module count changed: got %d want %d", len(native), tc.count)
			}
			native = slices.DeleteFunc(native, func(entry string) bool {
				return strings.Contains(entry, "&customscripts.CustomScriptsModule{") ||
					(tc.factory != "dependenciesModules" && entry == "conditional=false &artifact.UnArchiveModule{Skip: noArtifact}") ||
					entry == "conditional=false &os.RepositoryModule{Skip: noArtifact || !runtime.Arg.InstallPackages}" ||
					entry == "conditional=false &images.CopyImagesToRegistryModule{Skip: skipPushImages}" ||
					entry == "conditional=true &storage.DeployLocalVolumeModule{Skip: !explicitLocal}"
			})
			if !reflect.DeepEqual(native, actual) {
				for i := 0; i < len(native) && i < len(actual); i++ {
					if native[i] != actual[i] {
						t.Errorf("module %d: native %s != plan %s", i+1, native[i], actual[i])
					}
				}
				t.Fatalf("pipeline modules or skip expressions differ")
			}
			a := skipAssignments(t, filepath.Join("..", tc.file), tc.native)
			if tc.factory != "dependenciesModules" {
				a = slices.DeleteFunc(a, func(s string) bool {
					return s == `noArtifact := runtime.Arg.Artifact == ""` || strings.HasPrefix(s, "skipPushImages := ")
				})
			}
			if b := skipAssignments(t, "plan.go", tc.factory); !slices.Equal(a, b) {
				t.Fatalf("skip inputs differ: native %v, plan %v", a, b)
			}
			if tc.conditional && (guard != "!runtime.Arg.OnlyEtcd" || actualGuard != guard) {
				t.Fatalf("OnlyEtcd guard: %q / %q", guard, actualGuard)
			}
		})
	}
}

func skipAssignments(t *testing.T, filename, funcName string) []string {
	t.Helper()
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, filename, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != funcName {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			a, ok := n.(*ast.AssignStmt)
			if !ok || len(a.Lhs) != 1 {
				return true
			}
			id, ok := a.Lhs[0].(*ast.Ident)
			if !ok || (id.Name != "noArtifact" && id.Name != "skipPushImages" && id.Name != "useCeph") {
				return true
			}
			var b bytes.Buffer
			if err := format.Node(&b, fs, a); err != nil {
				t.Fatal(err)
			}
			out = append(out, b.String())
			return true
		})
	}
	return out
}
func moduleExpressions(t *testing.T, filename, funcName string) ([]string, string) {
	t.Helper()
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, filename, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var found *ast.FuncDecl
	for _, d := range file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Name.Name == funcName {
			found = f
			break
		}
	}
	if found == nil {
		t.Fatalf("missing %s", funcName)
	}
	render := func(n ast.Node) string {
		var b bytes.Buffer
		if err := format.Node(&b, fs, n); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	var out []string
	var guard string
	conditional := 0
	var stack []bool
	ast.Inspect(found.Body, func(n ast.Node) bool {
		if n == nil {
			if stack[len(stack)-1] {
				conditional--
			}
			stack = stack[:len(stack)-1]
			return true
		}
		isGuard := false
		if x, ok := n.(*ast.IfStmt); ok && strings.Contains(render(x.Cond), "OnlyEtcd") {
			guard = render(x.Cond)
			isGuard = true
			conditional++
		}
		stack = append(stack, isGuard)
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		arr, ok := lit.Type.(*ast.ArrayType)
		if !ok {
			return true
		}
		sel, ok := arr.Elt.(*ast.SelectorExpr)
		if !ok || render(sel) != "module.Module" {
			return true
		}
		for _, item := range lit.Elts {
			out = append(out, fmt.Sprintf("conditional=%t %s", conditional > 0, render(item)))
		}
		return true
	})
	return out, guard
}

func TestPlanStagesAndOverrides(t *testing.T) {
	runtime := func() *common.KubeRuntime { return &common.KubeRuntime{Cluster: &api.ClusterSpec{}} }
	r := Runtimes{runtime(), runtime(), runtime(), runtime()}
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState(ConfigLock{})
	if err := store.Create(state); err != nil {
		t.Fatal(err)
	}
	e, err := NewExecutor(r, ExecutorOptions{Artifact: "bundle.tar.gz", WorkDir: "/work", Store: store})
	if err != nil {
		t.Fatal(err)
	}
	if r.Dependencies.Arg.Artifact != "bundle.tar.gz" || r.Registry.Arg.Artifact != "" || r.Images.Arg.ImagesDir != "/work/images" || r.Cluster.Arg.Artifact != "" || !r.Cluster.Arg.SkipConfirmCheck {
		t.Fatal("pipeline overrides differ")
	}
	want := map[int]int{2: 2, 3: 5, 4: 8, 5: 23, 6: 6, 7: 32, 8: 10}
	for stage, sections := range e.stages {
		n := 0
		for _, s := range sections {
			n += s.end - s.start
			for i := s.start; i < s.end; i++ {
				id := fmt.Sprintf("%s%02d", s.source.prefix, i+1)
				if state.stepStage(id) != stage {
					t.Fatalf("%s is scheduled in stage %d, recorded in stage %d", id, stage, state.stepStage(id))
				}
			}
		}
		if n != want[stage] {
			t.Fatalf("stage %d count %d, want %d", stage, n, want[stage])
		}
	}
	if !e.stages[4][0].skip || !e.stages[4][1].skip || e.stages[4][2].skip {
		t.Fatal("registry skip must not skip image push")
	}
	r.Cluster.Arg.OnlyEtcd = true
	e, err = NewExecutor(r, ExecutorOptions{Artifact: "bundle.tar.gz", WorkDir: "/work", StorageMode: "ceph", Store: store})
	if err == nil {
		t.Fatal("only-etcd must not start a full web installation")
	}
	if len(createModules(r.Cluster)) != 17 {
		t.Fatal("native OnlyEtcd module branch was not preserved")
	}
}
