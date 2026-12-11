/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"bytes"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/url"
	"time"

	"github.com/kubesphere/kubekey/v3/cmd/kk/pkg/container"
)

func PublicRegistryCA(ca, serving []byte, address string, now time.Time) (string, error) {
	if _, _, err := container.RegistryTrustOrigin(address); err != nil {
		return "", err
	}
	roots, intermediates := x509.NewCertPool(), x509.NewCertPool()
	remaining, output := ca, bytes.Buffer{}
	for len(bytes.TrimSpace(remaining)) > 0 {
		remaining = bytes.TrimSpace(remaining)
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return "", fmt.Errorf("registryTrust ca.crt must contain only public CA certificates")
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return "", fmt.Errorf("invalid public registry CA PEM")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 || now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
			return "", fmt.Errorf("registryTrust requires valid, unexpired CA certificates")
		}
		roots.AddCert(cert)
		if err := pem.Encode(&output, block); err != nil {
			return "", err
		}
		remaining = rest
	}
	if output.Len() == 0 {
		return "", fmt.Errorf("registryTrust TLS Secret is missing ca.crt")
	}
	var leaf *x509.Certificate
	remaining = serving
	for len(bytes.TrimSpace(remaining)) > 0 {
		remaining = bytes.TrimSpace(remaining)
		if !bytes.HasPrefix(remaining, []byte("-----BEGIN CERTIFICATE-----")) {
			return "", fmt.Errorf("invalid registry serving certificate PEM")
		}
		block, rest := pem.Decode(remaining)
		if block == nil || block.Type != "CERTIFICATE" {
			return "", fmt.Errorf("invalid registry serving certificate PEM")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return "", fmt.Errorf("invalid registry serving certificate")
		}
		if leaf == nil {
			leaf = cert
		} else {
			intermediates.AddCert(cert)
		}
		remaining = rest
	}
	if leaf == nil {
		return "", fmt.Errorf("registryTrust TLS Secret is missing tls.crt")
	}
	u, _ := url.Parse(address)
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: u.Hostname(), Roots: roots, Intermediates: intermediates, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return "", fmt.Errorf("registryTrust serving certificate does not match the configured registry or CA")
	}
	return output.String(), nil
}
