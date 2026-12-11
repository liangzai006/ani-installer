/*
Copyright 2026 The KubeSphere Authors.
Licensed under the Apache License, Version 2.0.
*/
package harbor

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ScannerDatabase struct {
	Archive        string
	SHA256         string
	DatabaseSHA256 string
	MetadataSHA256 string
}

type scannerManifest struct {
	DB struct {
		File   string `json:"file"`
		SHA256 string `json:"sha256"`
	} `json:"db"`
	JavaDB struct {
		File   string `json:"file"`
		SHA256 string `json:"sha256"`
	} `json:"javaDB"`
}

func ScannerMaterials(dir string) (ScannerDatabase, ScannerDatabase, error) {
	var manifest scannerManifest
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return ScannerDatabase{}, ScannerDatabase{}, err
	}
	if err = json.Unmarshal(raw, &manifest); err != nil {
		return ScannerDatabase{}, ScannerDatabase{}, err
	}
	if manifest.DB.File != "db.tar.gz" || manifest.JavaDB.File != "java-db.tar.gz" {
		return ScannerDatabase{}, ScannerDatabase{}, fmt.Errorf("invalid Trivy material manifest")
	}
	db := ScannerDatabase{Archive: filepath.Join(dir, manifest.DB.File), SHA256: manifest.DB.SHA256}
	java := ScannerDatabase{Archive: filepath.Join(dir, manifest.JavaDB.File), SHA256: manifest.JavaDB.SHA256}
	for _, item := range []ScannerDatabase{db, java} {
		f, err := os.Open(item.Archive)
		if err != nil {
			return db, java, err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		closeErr := f.Close()
		if err != nil {
			return db, java, err
		}
		if closeErr != nil {
			return db, java, closeErr
		}
		if hex.EncodeToString(h.Sum(nil)) != item.SHA256 {
			return db, java, fmt.Errorf("Trivy archive SHA256 mismatch: %s", item.Archive)
		}
	}
	return db, java, nil
}

const HarborScannerAnnotation = "kubekey.kubesphere.io/harbor-scanner"

const HarborScannerChecks = "cd /home/scanner/.cache && sha256sum -c .kubekey-digests"

func ScannerBinding(addon *HarborConfig) string {
	c := addon.Scanner
	data, _ := json.Marshal([]string{HarborNamespace(addon), addon.Name, c.CachePVC, c.StorageClass, c.Size, c.DB.SHA256, c.DB.DatabaseSHA256, c.DB.MetadataSHA256, c.JavaDB.SHA256, c.JavaDB.DatabaseSHA256, c.JavaDB.MetadataSHA256})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func ScannerDigests(c *HarborScannerConfig) string {
	return fmt.Sprintf("%s  trivy/db/trivy.db\n%s  trivy/db/metadata.json\n%s  trivy/java-db/trivy-java.db\n%s  trivy/java-db/metadata.json\n", c.DB.DatabaseSHA256, c.DB.MetadataSHA256, c.JavaDB.DatabaseSHA256, c.JavaDB.MetadataSHA256)
}

// Read only regular, pinned archives, reject links/extra members/duplicates and
// bound decompression. Hash compressed bytes before parsing, then hash each file.
func ExtractScannerDB(spec ScannerDatabase, java bool, destination string) error {
	return ExtractScannerDBResolved(&spec, java, destination)
}

func ExtractScannerDBResolved(spec *ScannerDatabase, java bool, destination string) error {
	info, err := os.Lstat(spec.Archive)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("Trivy database archive must be a local regular file")
	}
	f, err := os.Open(spec.Archive)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != spec.SHA256 {
		return fmt.Errorf("Trivy database archive SHA256 mismatch")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer z.Close()
	reader := tar.NewReader(z)
	dbName, version := "trivy.db", 2
	if java {
		dbName, version = "trivy-java.db", 1
	}
	wanted := map[string]string{dbName: spec.DatabaseSHA256, "metadata.json": spec.MetadataSHA256}
	seen := map[string]bool{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(header.Name, "./")
		if header.Typeflag == tar.TypeDir && (name == "." || name == "" || name == "./") {
			continue
		}
		limit := int64(4 << 30)
		if name == "metadata.json" {
			limit = 1 << 20
		}
		expected, wantedMember := wanted[name]
		if !wantedMember || seen[name] || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > limit {
			return fmt.Errorf("unexpected, duplicate or oversized Trivy database archive member")
		}
		seen[name] = true
		actual, err := WriteScannerMember(reader, filepath.Join(destination, name), expected)
		if err != nil {
			return err
		}
		if name == dbName {
			spec.DatabaseSHA256 = actual
		} else {
			spec.MetadataSHA256 = actual
		}
	}
	if len(seen) != 2 {
		return fmt.Errorf("Trivy database archive is incomplete")
	}
	// Consume gzip trailer too: archive checksum alone does not validate format.
	if _, err := io.Copy(io.Discard, io.LimitReader(z, 1<<20)); err != nil {
		return err
	}
	metadata, err := os.ReadFile(filepath.Join(destination, "metadata.json"))
	if err != nil {
		return err
	}
	var m struct {
		Version   int
		UpdatedAt time.Time
	}
	if json.Unmarshal(metadata, &m) != nil || m.Version != version || m.UpdatedAt.IsZero() || m.UpdatedAt.After(time.Now().Add(24*time.Hour)) {
		return fmt.Errorf("Trivy metadata has an invalid schema version or UpdatedAt")
	}
	return nil
}

func WriteScannerMember(src io.Reader, filename, expected string) (string, error) {
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(f, hash), src)
	closeErr := f.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if expected != "" && actual != expected {
		return "", fmt.Errorf("Trivy database member SHA256 mismatch")
	}
	return actual, nil
}

func PrepareScannerFiles(addon *HarborConfig, dir string) error {
	c := addon.Scanner
	for _, entry := range []struct {
		name string
		spec *ScannerDatabase
		java bool
	}{{"db", &c.DB, false}, {"java-db", &c.JavaDB, true}} {
		destination := filepath.Join(dir, "trivy", entry.name)
		if err := os.MkdirAll(destination, 0700); err != nil {
			return err
		}
		if err := ExtractScannerDBResolved(entry.spec, entry.java, destination); err != nil {
			return fmt.Errorf("Trivy %s: %w", entry.name, err)
		}
	}
	return os.WriteFile(filepath.Join(dir, ".kubekey-digests"), []byte(ScannerDigests(c)), 0600)
}
