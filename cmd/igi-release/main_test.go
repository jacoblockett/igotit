package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

func TestReleaseArchives(t *testing.T) {
	files := map[string][]byte{"igi": []byte("binary"), "install.sh": []byte("script"), "skills/igi/SKILL.md": []byte("skill")}
	for _, format := range []string{"zip", "tar"} {
		t.Run(format, func(t *testing.T) {
			seen := map[string]bool{}
			var data []byte
			var err error
			if format == "zip" {
				data, err = zipFiles(files)
			} else {
				data, err = tarFiles(files)
			}
			if err != nil {
				t.Fatal(err)
			}
			if format == "zip" {
				z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil {
					t.Fatal(err)
				}
				for _, f := range z.File {
					r, err := f.Open()
					if err != nil {
						t.Fatal(err)
					}
					b, err := io.ReadAll(r)
					r.Close()
					if err != nil || !bytes.Equal(b, files[f.Name]) {
						t.Fatal(f.Name, err)
					}
					if executable(f.Name) && f.Mode()&0111 == 0 {
						t.Fatal("missing executable mode")
					}
					seen[f.Name] = true
				}
			} else {
				gz, err := gzip.NewReader(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				r := tar.NewReader(gz)
				for {
					h, err := r.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					b, err := io.ReadAll(r)
					if err != nil || !bytes.Equal(b, files[h.Name]) {
						t.Fatal(h.Name, err)
					}
					if executable(h.Name) && h.Mode&0111 == 0 {
						t.Fatal("missing executable mode")
					}
					seen[h.Name] = true
				}
			}
			if len(seen) != len(files) {
				t.Fatal("incomplete archive")
			}
		})
	}
}
