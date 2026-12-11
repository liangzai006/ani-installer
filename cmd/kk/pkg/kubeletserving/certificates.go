/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package kubeletserving

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	certv1 "k8s.io/api/certificates/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"net"
	"strings"
	"time"
)

func Reconcile(ctx context.Context, client kubernetes.Interface, nodes map[string]net.IP, roots *x509.CertPool, existing map[string]bool, interval time.Duration) error {
	return poll(ctx, interval, func() error {
		list, err := client.CertificatesV1().CertificateSigningRequests().List(ctx, metav1.ListOptions{})
		if err != nil {
			return err
		}
		issued := map[string]bool{}
		for name, valid := range existing {
			if valid {
				issued[name] = true
			}
		}
		for _, item := range list.Items {
			name := strings.TrimPrefix(item.Spec.Username, "system:node:")
			ip, selected := nodes[name]
			if !selected || item.Spec.SignerName != certv1.KubeletServingSignerName {
				continue
			}
			request, err := ValidateCSR(&item, name, ip)
			if err != nil {
				// Ignore invalid, denied and historical foreign requests; never
				// approve them or let one obscure a valid current request.
				continue
			}
			approved := false
			for _, c := range item.Status.Conditions {
				approved = approved || c.Type == certv1.CertificateApproved && c.Status == corev1.ConditionTrue
			}
			if !approved {
				item.Status.Conditions = append(item.Status.Conditions, certv1.CertificateSigningRequestCondition{
					Type: certv1.CertificateApproved, Status: corev1.ConditionTrue,
					Reason: "KubeKeyDeclaredNode", Message: "Validated serving request against the declared node identity and InternalIP",
					LastUpdateTime: metav1.Now(), LastTransitionTime: metav1.Now(),
				})
				if _, err := client.CertificatesV1().CertificateSigningRequests().UpdateApproval(ctx, item.Name, &item, metav1.UpdateOptions{}); err != nil {
					return err
				}
			}
			if len(item.Status.Certificate) > 0 && VerifyCertificate(item.Status.Certificate, request, roots, ip) == nil {
				issued[name] = true
			}
		}
		if len(issued) != len(nodes) {
			return fmt.Errorf("trusted kubelet serving certificates issued for %d/%d declared nodes; check serverTLSBootstrap and pending CSRs", len(issued), len(nodes))
		}
		return nil
	})
}

func ValidateCSR(item *certv1.CertificateSigningRequest, node string, ip net.IP) (*x509.CertificateRequest, error) {
	if item.Spec.SignerName != certv1.KubeletServingSignerName || item.Spec.Username != "system:node:"+node {
		return nil, fmt.Errorf("serving CSR requester mismatch")
	}
	groups := map[string]bool{}
	for _, group := range item.Spec.Groups {
		if group != "system:nodes" && group != "system:authenticated" || groups[group] {
			return nil, fmt.Errorf("invalid serving CSR groups")
		}
		groups[group] = true
	}
	if !groups["system:nodes"] || !groups["system:authenticated"] {
		return nil, fmt.Errorf("serving CSR is not authenticated as a node")
	}
	for _, c := range item.Status.Conditions {
		if (c.Type == certv1.CertificateDenied || c.Type == certv1.CertificateFailed) && c.Status == corev1.ConditionTrue {
			return nil, fmt.Errorf("serving CSR denied or failed")
		}
	}
	usages := map[certv1.KeyUsage]bool{}
	for _, usage := range item.Spec.Usages {
		if usage != certv1.UsageDigitalSignature && usage != certv1.UsageKeyEncipherment && usage != certv1.UsageServerAuth || usages[usage] {
			return nil, fmt.Errorf("invalid serving CSR usage")
		}
		usages[usage] = true
	}
	if !usages[certv1.UsageDigitalSignature] || !usages[certv1.UsageServerAuth] {
		return nil, fmt.Errorf("serving CSR lacks required usages")
	}
	block, rest := pem.Decode(item.Spec.Request)
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(strings.TrimSpace(string(rest))) != 0 {
		return nil, fmt.Errorf("invalid serving CSR PEM")
	}
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		return nil, err
	}
	if err := request.CheckSignature(); err != nil {
		return nil, err
	}
	if !identityMatches(request.Subject, request.DNSNames, request.IPAddresses, node, ip) || len(request.URIs) != 0 || len(request.EmailAddresses) != 0 {
		return nil, fmt.Errorf("serving CSR subject or SAN exceeds the declared node")
	}
	for _, extension := range request.Extensions {
		if extension.Id.String() != "2.5.29.17" {
			return nil, fmt.Errorf("unexpected serving CSR extension")
		}
	}
	switch key := request.PublicKey.(type) {
	case *rsa.PublicKey:
		if key.N.BitLen() < 2048 {
			return nil, fmt.Errorf("weak serving CSR key")
		}
	case *ecdsa.PublicKey:
		if key.Curve.Params().BitSize < 256 {
			return nil, fmt.Errorf("weak serving CSR key")
		}
	default:
		return nil, fmt.Errorf("unsupported serving CSR key")
	}
	return request, nil
}

func identityMatches(subject pkix.Name, dns []string, ips []net.IP, node string, ip net.IP) bool {
	return subject.CommonName == "system:node:"+node && len(subject.Organization) == 1 && subject.Organization[0] == "system:nodes" && len(subject.Names) == 2 && len(ips) == 1 && ips[0].Equal(ip) && len(dns) <= 1 && (len(dns) == 0 || dns[0] == node)
}

func TrustedCertificate(data []byte, node string, ip net.IP, roots *x509.CertPool) bool {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" || len(strings.TrimSpace(string(rest))) != 0 {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.IsCA || len(cert.URIs) != 0 || len(cert.EmailAddresses) != 0 || !identityMatches(cert.Subject, cert.DNSNames, cert.IPAddresses, node, ip) {
		return false
	}
	_, err = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: ip.String(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err == nil
}

func VerifyCertificate(data []byte, request *x509.CertificateRequest, roots *x509.CertPool, ip net.IP) error {
	block, _ := pem.Decode(data)
	if block == nil {
		return fmt.Errorf("serving certificate missing")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	if cert.IsCA || string(cert.RawSubject) != string(request.RawSubject) || string(cert.RawSubjectPublicKeyInfo) != string(request.RawSubjectPublicKeyInfo) || len(cert.IPAddresses) != 1 || !cert.IPAddresses[0].Equal(ip) || len(cert.DNSNames) != len(request.DNSNames) || len(cert.URIs) != 0 || len(cert.EmailAddresses) != 0 {
		return fmt.Errorf("issued kubelet certificate differs from validated request")
	}
	for n := range cert.DNSNames {
		if cert.DNSNames[n] != request.DNSNames[n] {
			return fmt.Errorf("issued kubelet certificate DNS mismatch")
		}
	}
	_, err = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: ip.String(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	return err
}

func PublishCA(ctx context.Context, client kubernetes.Interface, namespace, name, owner, ca string) error {
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Annotations: map[string]string{"kubekey.kubesphere.io/addon": owner}},
		Data:       map[string]string{"ca.crt": ca},
	}
	maps := client.CoreV1().ConfigMaps(cm.Namespace)
	current, err := maps.Get(ctx, cm.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		_, err = maps.Create(ctx, cm, metav1.CreateOptions{})
		return err
	}
	if err != nil {
		return err
	}
	if current.Annotations["kubekey.kubesphere.io/addon"] != owner || current.Data["ca.crt"] != ca {
		return fmt.Errorf("kubelet CA ConfigMap has a different owner or CA; explicit trust migration is required")
	}
	return nil
}

func poll(ctx context.Context, interval time.Duration, check func() error) error {
	var last error
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("kubelet serving certificate preparation timed out or canceled: %w (last error: %v)", ctx.Err(), last)
		}
		last = check()
		if last == nil {
			return nil
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}
