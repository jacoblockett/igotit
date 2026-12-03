// igi-release prepares archives locally. Publishing is a separate manual gh action.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func main() {
	out := flag.String("out", ".build/releases", "output directory")
	target := flag.String("target", "windows/amd64,windows/arm64,darwin/amd64,darwin/arm64,linux/amd64,linux/arm64", "OS/architecture pairs")
	tag := flag.String("tag", "", "release tag (defaults to the tag at HEAD)")
	flag.Parse()
	if *tag == "" {
		b, err := exec.Command("git", "describe", "--tags", "--exact-match", "HEAD").Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "Supply the release tag with -tag, or build from a tagged commit.")
			os.Exit(1)
		}
		*tag = strings.TrimSpace(string(b))
	}
	if err := build(*out, strings.Split(*target, ","), *tag); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(out string, targets []string, tag string) error {
	if err := validTag(tag); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(out, ".build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	base := map[string][]byte{}
	for _, name := range []string{"LICENSE", "README.md", "docs/setup.md"} {
		b, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		base[name] = b
	}
	for _, name := range []string{"install.sh", "install.ps1"} {
		b, err := os.ReadFile(filepath.Join("scripts", name))
		if err != nil {
			return err
		}
		base[name] = b
	}
	err = filepath.WalkDir("skills/igotit", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in skill package: %s", name)
		}
		if !d.IsDir() {
			b, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			base[filepath.ToSlash(name)] = b
		}
		return nil
	})
	if err != nil {
		return err
	}
	var sums strings.Builder
	seen := map[string]bool{}
	for _, target := range targets {
		if seen[target] {
			return fmt.Errorf("duplicate target %s", target)
		}
		seen[target] = true
		parts := strings.Split(target, "/")
		if len(parts) != 2 || !strings.Contains("|windows|darwin|linux|", "|"+parts[0]+"|") || parts[1] != "amd64" && parts[1] != "arm64" {
			return fmt.Errorf("unsupported target %s", target)
		}
		files := map[string][]byte{}
		for name, b := range base {
			files[name] = b
		}
		for _, command := range []string{"igi", "igi-setup"} {
			name := command
			if parts[0] == "windows" {
				name += ".exe"
			}
			binary := filepath.Join(tmp, name)
			cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", "-X=igotit/internal/buildinfo.Tag="+tag, "-o", binary, "./cmd/"+command)
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+parts[0], "GOARCH="+parts[1])
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			fmt.Printf("Building %s for %s\n", command, target)
			if err := cmd.Run(); err != nil {
				return err
			}
			b, err := os.ReadFile(binary)
			if err != nil {
				return err
			}
			files[name] = b
		}
		keys := sortedKeys(files)
		var manifest strings.Builder
		for _, name := range keys {
			fmt.Fprintf(&manifest, "%s  %s\n", sum(files[name]), name)
		}
		files["checksums.txt"] = []byte(manifest.String())
		var data []byte
		ext := ".tar.gz"
		if parts[0] == "windows" {
			data, err = zipFiles(files)
			ext = ".zip"
		} else {
			data, err = tarFiles(files)
		}
		if err != nil {
			return err
		}
		name := "igotit_" + tag + "_" + parts[0] + "_" + parts[1] + ext
		if err := os.WriteFile(filepath.Join(out, name), data, 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum(data), name)
	}
	if err := os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	fmt.Println("Archives prepared. Publish or replace release assets manually with gh; no remote changes were made.")
	return nil
}

func validTag(tag string) error {
	if tag == "" {
		return fmt.Errorf("a release tag is required")
	}
	for i, c := range tag {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if i > 0 && strings.ContainsRune("._+-", c) {
			continue
		}
		return fmt.Errorf("release tag must be a plain tag name, such as v1.0.0")
	}
	return nil
}
func sortedKeys(files map[string][]byte) []string {
	keys := []string{}
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
func executable(name string) bool {
	return name == "igi" || name == "igi-setup" || name == "install.sh" || strings.HasSuffix(name, ".exe")
}
func zipFiles(files map[string][]byte) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range sortedKeys(files) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetModTime(time.Unix(0, 0).UTC())
		if executable(name) {
			h.SetMode(0755)
		} else {
			h.SetMode(0644)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
func tarFiles(files map[string][]byte) ([]byte, error) {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	t := tar.NewWriter(gz)
	for _, name := range sortedKeys(files) {
		mode := int64(0644)
		if executable(name) {
			mode = 0755
		}
		data := files[name]
		if err := t.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(data)), ModTime: time.Unix(0, 0)}); err != nil {
			return nil, err
		}
		if _, err := t.Write(data); err != nil {
			return nil, err
		}
	}
	if err := t.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
