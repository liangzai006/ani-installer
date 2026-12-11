/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const HarborBindingAnnotation = "kubekey.kubesphere.io/harbor-binding"

type HarborAPI struct {
	Origin, Authority, Password, CA string
	Username                        string
	HTTP                            *http.Client
}

func NewHarborAPI(ctx context.Context, core coreclient.CoreV1Interface, addon *HarborConfig) (*HarborAPI, error) {
	c := addon
	origin, authority, err := container.RegistryTrustOrigin(c.URL)
	if err != nil {
		return nil, err
	}
	secret, err := core.Secrets(HarborNamespace(addon)).Get(ctx, c.TLSSecret, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read Harbor TLS Secret: %w", err)
	}
	ca, err := PublicRegistryCA(secret.Data["ca.crt"], secret.Data["tls.crt"], origin, time.Now())
	if err != nil {
		return nil, err
	}
	admin, err := core.Secrets(HarborNamespace(addon)).Get(ctx, c.AdminSecret, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("read Harbor admin Secret: %w", err)
	}
	password := string(admin.Data["HARBOR_ADMIN_PASSWORD"])
	if password == "" {
		return nil, fmt.Errorf("Harbor admin credential is missing")
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(ca))
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 10 * time.Second}
	return &HarborAPI{Origin: origin, Authority: authority, Password: password, CA: ca, HTTP: &http.Client{
		Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Do not include request/response bodies or credentials in errors or logs.
func (h *HarborAPI) Request(ctx context.Context, method, path string, body, out interface{}) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, fmt.Errorf("encode Harbor API request")
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.Origin+"/api/v2.0/"+path, reader)
	if err != nil {
		return 0, fmt.Errorf("create Harbor API request")
	}
	username := h.Username
	if username == "" {
		username = "admin"
	}
	req.SetBasicAuth(username, h.Password)
	req.Header.Set("Content-Type", "application/json")
	if strings.Contains(path, "/artifacts/") {
		req.Header.Set("X-Accept-Vulnerabilities", "application/vnd.security.vulnerability.report; version=1.1")
	}
	if strings.HasPrefix(path, "projects/") {
		req.Header.Set("X-Is-Resource-Name", "true")
	}
	resp, err := h.HTTP.Do(req)
	if err != nil {
		return 0, fmt.Errorf("Harbor API %s request failed", method)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		limit := int64(1 << 20)
		if strings.HasSuffix(path, "/additions/vulnerabilities") {
			limit = 32 << 20
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil || int64(len(data)) > limit || json.Unmarshal(data, out) != nil {
			return resp.StatusCode, fmt.Errorf("Harbor API returned invalid JSON")
		}
	}
	return resp.StatusCode, nil
}

func (h *HarborAPI) RobotNamePrefix(ctx context.Context) (string, error) {
	var configuration struct {
		RobotNamePrefix *struct {
			Value *string `json:"value"`
		} `json:"robot_name_prefix"`
	}
	code, err := h.Request(ctx, http.MethodGet, "configurations", nil, &configuration)
	if err != nil {
		return "", fmt.Errorf("read Harbor robot name prefix: %w", err)
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("read Harbor robot name prefix: HTTP %d", code)
	}
	if configuration.RobotNamePrefix == nil || configuration.RobotNamePrefix.Value == nil {
		return "", fmt.Errorf("Harbor configuration is missing robot_name_prefix.value")
	}
	return *configuration.RobotNamePrefix.Value, nil
}

type HarborProject struct {
	ID         int64             `json:"project_id"`
	Name       string            `json:"name"`
	Metadata   map[string]string `json:"metadata"`
	RegistryID int64             `json:"registry_id"`
}

type HarborAccess struct {
	Resource string `json:"resource"`
	Action   string `json:"action"`
	Effect   string `json:"effect"`
}

type HarborPermission struct {
	Kind      string         `json:"kind"`
	Namespace string         `json:"namespace"`
	Access    []HarborAccess `json:"access"`
}

type HarborRobot struct {
	ID          int64              `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Level       string             `json:"level"`
	Disable     bool               `json:"disable"`
	ExpiresAt   int64              `json:"expires_at"`
	Permissions []HarborPermission `json:"permissions"`
}

type HarborCredential struct {
	ID                        int64
	Name, ShortName, Password string
}

type HarborBinding struct {
	Identity, Token string
	ProjectID       int64
	Creating        bool
	Push, Pull      HarborCredential
}

func HarborBindingIdentity(addon *HarborConfig, project HarborProjectSpec) string {
	origin, _, _ := container.RegistryTrustOrigin(addon.URL)
	data, _ := json.Marshal([]interface{}{HarborNamespace(addon), addon.Name, origin, project})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func HarborPermissions(project string, push bool) []HarborPermission {
	access := []HarborAccess{{Resource: "repository", Action: "pull", Effect: "allow"}}
	if push {
		access = append(access, HarborAccess{Resource: "repository", Action: "push", Effect: "allow"})
	}
	return []HarborPermission{{Kind: "project", Namespace: project, Access: access}}
}

func (h *HarborAPI) Project(ctx context.Context, name string) (*HarborProject, int, error) {
	var project HarborProject
	code, err := h.Request(ctx, http.MethodGet, "projects/"+url.PathEscape(name), nil, &project)
	return &project, code, err
}

func (h *HarborAPI) EnsureProject(ctx context.Context, core coreclient.CoreV1Interface, addon *HarborConfig, spec HarborProjectSpec) (*corev1.Secret, *HarborBinding, error) {
	identity := HarborBindingIdentity(addon, spec)
	name := "kk-harbor-" + identity[:20]
	secrets := core.Secrets(HarborNamespace(addon))
	stored, err := secrets.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, code, readErr := h.Project(ctx, spec.Name)
		if readErr != nil || code != http.StatusNotFound {
			return nil, nil, fmt.Errorf("Harbor project %s exists without a binding or could not be checked; refusing adoption", spec.Name)
		}
		for _, target := range []string{spec.PushSecret, spec.PullSecret} {
			_, err := core.Secrets(spec.Namespace).Get(ctx, target, metav1.GetOptions{})
			if !apierrors.IsNotFound(err) {
				return nil, nil, fmt.Errorf("Harbor output Secret %s/%s already exists or could not be checked", spec.Namespace, target)
			}
		}
		token, randomErr := HarborRandom()
		if randomErr != nil {
			return nil, nil, randomErr
		}
		push, randomErr := HarborRandom()
		if randomErr != nil {
			return nil, nil, randomErr
		}
		pull, randomErr := HarborRandom()
		if randomErr != nil {
			return nil, nil, randomErr
		}
		binding := HarborBinding{Identity: identity, Token: token, Push: HarborCredential{ShortName: "kk-" + token[:12] + "-push", Password: "Aa1-" + push}, Pull: HarborCredential{ShortName: "kk-" + token[:12] + "-pull", Password: "Aa1-" + pull}}
		data, _ := json.Marshal(binding)
		stored, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: map[string]string{HarborBindingAnnotation: identity}}, Type: corev1.SecretTypeOpaque, Data: map[string][]byte{"binding.json": data}}, metav1.CreateOptions{})
		if apierrors.IsAlreadyExists(err) {
			stored, err = secrets.Get(ctx, name, metav1.GetOptions{})
		}
	}
	if err != nil {
		return nil, nil, fmt.Errorf("prepare Harbor binding Secret: %w", err)
	}
	var binding HarborBinding
	if stored.Annotations[HarborBindingAnnotation] != identity || json.Unmarshal(stored.Data["binding.json"], &binding) != nil || binding.Identity != identity || len(binding.Token) != 32 || binding.Push.Password == "" || binding.Pull.Password == "" || binding.Push.Password == binding.Pull.Password {
		return nil, nil, fmt.Errorf("Harbor binding is invalid; refusing credential regeneration")
	}
	project, code, err := h.Project(ctx, spec.Name)
	if err != nil {
		return nil, nil, err
	}
	if code == http.StatusNotFound && binding.ProjectID == 0 {
		binding.Creating = true
		stored, err = SaveHarborBinding(ctx, core, HarborNamespace(addon), stored, &binding)
		if err != nil {
			return nil, nil, err
		}
		code, err = h.Request(ctx, http.MethodPost, "projects", map[string]interface{}{"project_name": spec.Name, "metadata": map[string]string{"public": "false", "auto_scan": "false"}}, nil)
		if err != nil || code != http.StatusCreated {
			return nil, nil, fmt.Errorf("create Harbor project %s failed; inspect pending binding before retry", spec.Name)
		}
		project, code, err = h.Project(ctx, spec.Name)
		if err != nil || code != http.StatusOK || project.ID <= 0 {
			return nil, nil, fmt.Errorf("read newly created Harbor project %s", spec.Name)
		}
		binding.ProjectID, binding.Creating = project.ID, false
		stored, err = SaveHarborBinding(ctx, core, HarborNamespace(addon), stored, &binding)
		if err != nil {
			return nil, nil, err
		}
	}
	if err != nil || code != http.StatusOK || binding.ProjectID <= 0 || project.ID != binding.ProjectID || project.Name != spec.Name || project.Metadata["public"] != "false" || project.RegistryID != 0 {
		return nil, nil, fmt.Errorf("Harbor project %s differs from its binding or has an uncertain creation; refusing adoption", spec.Name)
	}
	return stored, &binding, nil
}

func SaveHarborBinding(ctx context.Context, core coreclient.CoreV1Interface, namespace string, stored *corev1.Secret, binding *HarborBinding) (*corev1.Secret, error) {
	updated := stored.DeepCopy()
	data, _ := json.Marshal(binding)
	updated.Data["binding.json"] = data
	result, err := core.Secrets(namespace).Update(ctx, updated, metav1.UpdateOptions{})
	if err != nil {
		return nil, fmt.Errorf("save Harbor binding: %w", err)
	}
	return result, nil
}

func CheckHarborRobot(robot HarborRobot, credential HarborCredential, binding *HarborBinding, project string, push bool) error {
	if robot.ID <= 0 || (credential.ID != 0 && credential.ID != robot.ID) || (credential.Name != "" && credential.Name != robot.Name) || !strings.HasSuffix(robot.Name, project+"+"+credential.ShortName) || robot.Description != "KubeKey:"+binding.Token || robot.Level != "project" || robot.Disable || robot.ExpiresAt <= time.Now().Unix() || len(robot.Permissions) != 1 {
		return fmt.Errorf("Harbor robot identity, status or expiry differs from its binding")
	}
	p := robot.Permissions[0]
	if p.Kind != "project" || p.Namespace != project {
		return fmt.Errorf("Harbor robot has permissions outside its project")
	}
	keys := func(access []HarborAccess) []string {
		out := []string{}
		for _, a := range access {
			out = append(out, a.Resource+":"+a.Action+":"+a.Effect)
		}
		sort.Strings(out)
		return out
	}
	if !reflect.DeepEqual(keys(p.Access), keys(HarborPermissions(project, push)[0].Access)) {
		return fmt.Errorf("Harbor robot permissions differ from the declared role")
	}
	return nil
}

func (h *HarborAPI) EnsureRobot(ctx context.Context, binding *HarborBinding, project string, push bool) error {
	credential := &binding.Pull
	if push {
		credential = &binding.Push
	}
	initialBinding := credential.ID == 0
	var found *HarborRobot
	if credential.ID != 0 {
		var robot HarborRobot
		code, err := h.Request(ctx, http.MethodGet, fmt.Sprintf("robots/%d", credential.ID), nil, &robot)
		if err != nil || code != http.StatusOK {
			return fmt.Errorf("bound Harbor robot is missing or unavailable; refusing replacement")
		}
		found = &robot
	} else {
		for page := 1; page <= 100; page++ {
			var robots []HarborRobot
			query := url.Values{"q": {fmt.Sprintf("Level=project,ProjectID=%d,name=~%s", binding.ProjectID, credential.ShortName)}, "page_size": {"100"}, "page": {fmt.Sprint(page)}}
			code, err := h.Request(ctx, http.MethodGet, "robots?"+query.Encode(), nil, &robots)
			if err != nil || code != http.StatusOK {
				return fmt.Errorf("list Harbor robots")
			}
			for _, robot := range robots {
				if strings.HasSuffix(robot.Name, project+"+"+credential.ShortName) {
					if found != nil {
						return fmt.Errorf("duplicate Harbor robot identity")
					}
					copy := robot
					found = &copy
				}
			}
			if len(robots) < 100 {
				break
			}
			if page == 100 {
				return fmt.Errorf("Harbor robot listing exceeded limit")
			}
		}
		if found == nil {
			var created struct {
				ID     int64  `json:"id"`
				Name   string `json:"name"`
				Secret string `json:"secret"`
			}
			body := map[string]interface{}{"name": credential.ShortName, "description": "KubeKey:" + binding.Token, "level": "project", "duration": 365, "permissions": HarborPermissions(project, push)}
			code, err := h.Request(ctx, http.MethodPost, "robots", body, &created)
			if err != nil || code != http.StatusCreated || created.ID <= 0 {
				return fmt.Errorf("create Harbor robot failed; saved credential remains available for retry")
			}
			var robot HarborRobot
			code, err = h.Request(ctx, http.MethodGet, fmt.Sprintf("robots/%d", created.ID), nil, &robot)
			if err != nil || code != http.StatusOK {
				return fmt.Errorf("read created Harbor robot")
			}
			found = &robot
		}
	}
	if err := CheckHarborRobot(*found, *credential, binding, project, push); err != nil {
		return err
	}
	// Harbor's CreateRobot generates its own secret. Set the pre-persisted
	// credential only while binding a new/uncommitted, ownership-checked robot.
	// Retrying this stage applies the same value; initialized robots never rotate.
	if initialBinding {
		code, err := h.Request(ctx, http.MethodPatch, fmt.Sprintf("robots/%d", found.ID), map[string]string{"secret": credential.Password}, nil)
		if err != nil || (code != http.StatusOK && code != http.StatusNoContent) {
			return fmt.Errorf("bind saved Harbor robot credential")
		}
	}
	credential.ID, credential.Name = found.ID, found.Name
	return nil
}

func (h *HarborAPI) PublishHarborCredential(ctx context.Context, core coreclient.CoreV1Interface, project HarborProjectSpec, name string, credential HarborCredential, token string) error {
	auth := map[string]interface{}{"auths": map[string]interface{}{h.Authority: map[string]string{"username": credential.Name, "password": credential.Password, "auth": base64.StdEncoding.EncodeToString([]byte(credential.Name + ":" + credential.Password))}}}
	dockerConfig, _ := json.Marshal(auth)
	data := map[string][]byte{corev1.DockerConfigJsonKey: dockerConfig, "username": []byte(credential.Name), "password": []byte(credential.Password), "registry": []byte(h.Authority), "project": []byte(project.Name), "ca.crt": []byte(h.CA)}
	secrets := core.Secrets(project.Namespace)
	existing, err := secrets.Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = secrets.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: map[string]string{HarborBindingAnnotation: token}}, Type: corev1.SecretTypeDockerConfigJson, Data: data}, metav1.CreateOptions{})
		if !apierrors.IsAlreadyExists(err) {
			return err
		}
		existing, err = secrets.Get(ctx, name, metav1.GetOptions{})
	}
	if err != nil {
		return fmt.Errorf("read Harbor business credential: %w", err)
	}
	if existing.Annotations[HarborBindingAnnotation] != token || existing.Type != corev1.SecretTypeDockerConfigJson || !reflect.DeepEqual(existing.Data, data) {
		return fmt.Errorf("Harbor output Secret %s/%s differs from its binding; refusing overwrite", project.Namespace, name)
	}
	return nil
}
