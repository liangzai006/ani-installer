package webinstaller

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
)

var (
	bootstrapTokenPattern = regexp.MustCompile(`\b[a-z0-9]{6}\.[a-z0-9]{16}\b`)
	certificateKeyPattern = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)
	databaseURLPattern    = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql)://[^\s\"']+`)
	passwordPattern       = regexp.MustCompile(`(?i)(["']?(?:password|private[_-]?key|bootstrap[_-]?token|certificate[_-]?key|client[_-]?secret|api[_-]?key|secret[_-]?key|token|dsn)["']?\s*[=:]\s*)(?:"[^"]*"|'[^']*'|[^\s,;}]+)`)
	authorizationPattern  = regexp.MustCompile(`(?i)(authorization["']?\s*[=:]\s*["']?)(?:bearer|basic)\s+[^\s"']+`)
	pemBeginPattern       = regexp.MustCompile(`-----BEGIN [^-\n]*PRIVATE KEY-----`)
	pemEndPattern         = regexp.MustCompile(`-----END [^-\n]*PRIVATE KEY-----`)
)

type redactor struct {
	mu       sync.Mutex
	secrets  []string
	pemDepth int
}

func newRedactor(cfg *Config) *redactor {
	r := &redactor{}
	if cfg == nil {
		return r
	}
	for _, host := range cfg.Cluster.Spec.Hosts {
		r.add(host.Password)
		r.add(host.PrivateKey)
	}
	var auths map[string]struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if json.Unmarshal(cfg.Cluster.Spec.Registry.Auths.Raw, &auths) == nil {
		for _, a := range auths {
			r.add(a.Password)
		}
	}
	return r
}
func (r *redactor) add(secret string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if secret == "" {
		return
	}
	r.secrets = append(r.secrets, secret)
	if encoded, err := json.Marshal(secret); err == nil {
		r.secrets = append(r.secrets, strings.Trim(string(encoded), `"`))
	}
	for _, line := range strings.Split(secret, "\n") {
		if line != "" && line != secret {
			r.secrets = append(r.secrets, line)
		}
	}
}
func (r *redactor) line(line string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	begins := len(pemBeginPattern.FindAllStringIndex(line, -1))
	ends := len(pemEndPattern.FindAllStringIndex(line, -1))
	if r.pemDepth > 0 || begins > 0 {
		r.pemDepth += begins - ends
		if r.pemDepth < 0 {
			r.pemDepth = 0
		}
		return "[REDACTED]"
	}
	for _, secret := range r.secrets {
		line = strings.ReplaceAll(line, secret, "[REDACTED]")
	}
	line = databaseURLPattern.ReplaceAllString(line, "[REDACTED-DSN]")
	line = authorizationPattern.ReplaceAllString(line, "${1}[REDACTED]")
	line = passwordPattern.ReplaceAllString(line, "${1}[REDACTED]")
	line = bootstrapTokenPattern.ReplaceAllString(line, "[REDACTED-TOKEN]")
	line = certificateKeyPattern.ReplaceAllString(line, "[REDACTED-KEY]")
	return line
}
