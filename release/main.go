// Command release builds everything that a version is installed from, into
// dist/: the archives for GitHub Releases with their checksums, the npm
// packages and the Homebrew formula. All of them have the same binaries.
//
//	go run ./release v1.2.3
//
// It publishes nothing. The same commit gives the same files on any computer,
// so it only runs with the Go version in go.mod, and none of the files has a
// name or a path from the computer it ran on.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"text/template"
	"time"
)

const (
	repo        = "https://github.com/factbed/cli"
	npmName     = "@factbed/cli"
	description = "Read, write and search Factbed facts from the terminal"
)

type platform struct{ goos, goarch, npmOS, npmCPU string }

var platforms = []platform{
	{"darwin", "arm64", "darwin", "arm64"},
	{"darwin", "amd64", "darwin", "x64"},
	{"linux", "arm64", "linux", "arm64"},
	{"linux", "amd64", "linux", "x64"},
	{"windows", "arm64", "win32", "arm64"},
	{"windows", "amd64", "win32", "x64"},
}

func (p platform) binary() string {
	if p.goos == "windows" {
		return "factbed.exe"
	}
	return "factbed"
}

// file is one in an archive.
type file struct {
	name string
	mode int64
	data []byte
}

// Every file in an archive has this date, so that the same commit gives the
// same archive. A zip can't have an earlier one.
var fileDate = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

var versionTag = regexp.MustCompile(`^v(\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?)$`)

var toolchainLine = regexp.MustCompile(`(?m)^toolchain (\S+)$`)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || !versionTag.MatchString(args[0]) {
		return fmt.Errorf("usage: go run ./release v1.2.3")
	}
	version := strings.TrimPrefix(args[0], "v")
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		return fmt.Errorf("run this at the top of the repo: %w", err)
	}
	toolchain := toolchainLine.FindSubmatch(gomod)
	if toolchain == nil {
		return fmt.Errorf("go.mod has no toolchain line")
	}
	// A newer Go than the one in go.mod is used as it is, and both its compiler
	// and its compression can give other files
	if want := string(toolchain[1]); runtime.Version() != want {
		return fmt.Errorf("this is %s, and a release needs %s: GOTOOLCHAIN=%s go run ./release %s", runtime.Version(), want, want, args[0])
	}
	license, err := os.ReadFile("LICENSE")
	if err != nil {
		return err
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		return err
	}
	if err := os.RemoveAll("dist"); err != nil {
		return err
	}
	if err := os.MkdirAll("dist", 0o755); err != nil {
		return err
	}

	var checksums strings.Builder
	sums := map[string]string{} // by goos_goarch, for the formula
	optional := map[string]string{}
	for _, p := range platforms {
		binary, err := build(p, version)
		if err != nil {
			return err
		}
		files := []file{{p.binary(), 0o755, binary}, {"LICENSE", 0o644, license}, {"README.md", 0o644, readme}}
		name := fmt.Sprintf("factbed_%s_%s_%s", version, p.goos, p.goarch)
		pack := tarball
		if p.goos == "windows" {
			name, pack = name+".zip", zipped
		} else {
			name += ".tar.gz"
		}
		archive, err := pack(files)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join("dist", name), archive, 0o644); err != nil {
			return err
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(archive))
		sums[p.goos+"_"+p.goarch] = sum
		fmt.Fprintf(&checksums, "%s  %s\n", sum, name)

		pkg := fmt.Sprintf("cli-%s-%s", p.npmOS, p.npmCPU)
		optional["@factbed/"+pkg] = version
		if err := npmPackage(pkg, map[string]any{
			"name":        "@factbed/" + pkg,
			"version":     version,
			"description": fmt.Sprintf("The %s %s binary of %s", p.npmOS, p.npmCPU, npmName),
			"os":          []string{p.npmOS},
			"cpu":         []string{p.npmCPU},
			"files":       []string{"bin"},
		}, []file{
			{"bin/" + p.binary(), 0o755, binary},
			{"LICENSE", 0o644, license},
			{"README.md", 0o644, fmt.Appendf(nil, "# @factbed/%s\n\nA part of [%s](https://www.npmjs.com/package/%s). Install that one instead.\n", pkg, npmName, npmName)},
		}); err != nil {
			return err
		}
	}
	if err := os.WriteFile("dist/checksums.txt", []byte(checksums.String()), 0o644); err != nil {
		return err
	}

	launcher, err := os.ReadFile("npm/factbed.js")
	if err != nil {
		return err
	}
	if err := npmPackage("cli", map[string]any{
		"name":                 npmName,
		"version":              version,
		"description":          description,
		"keywords":             []string{"factbed", "cli", "facts", "agents"},
		"bin":                  map[string]string{"factbed": "bin/factbed.js"},
		"files":                []string{"bin"},
		"engines":              map[string]string{"node": ">=18"},
		"optionalDependencies": optional,
	}, []file{{"bin/factbed.js", 0o755, launcher}, {"LICENSE", 0o644, license}, {"README.md", 0o644, readme}}); err != nil {
		return err
	}
	return formula(version, sums)
}

func build(p platform, version string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "factbed-release")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, p.binary())
	// Without -trimpath the binary would have this computer's folders in it
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false",
		"-ldflags", "-s -w -X main.version="+version, "-o", out, "./cmd/factbed")
	// The rest are settings of this computer that would change the binary
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+p.goos, "GOARCH="+p.goarch,
		"GOTOOLCHAIN="+runtime.Version(), "GOENV=off", "GOWORK=off", "GOFLAGS=",
		"GOAMD64=v1", "GOARM64=v8.0", "GOEXPERIMENT=", "GOFIPS140=off")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("building for %s/%s: %w", p.goos, p.goarch, err)
	}
	return os.ReadFile(out)
}

func tarball(files []file) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		// No owner: tar would put the user's name there
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.data)), ModTime: fileDate}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func zipped(files []file) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: fileDate}
		h.SetMode(os.FileMode(f.mode))
		w, err := zw.CreateHeader(h)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// npmPackage writes a folder that npm can publish.
func npmPackage(dir string, manifest map[string]any, files []file) error {
	manifest["license"] = "MIT"
	manifest["author"] = "Factbed"
	manifest["homepage"] = "https://factbed.io"
	manifest["bugs"] = repo + "/issues"
	// Trusted publishing compares this with the repo that publishes
	manifest["repository"] = map[string]string{"type": "git", "url": "git+" + repo + ".git"}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	for _, f := range append(files, file{"package.json", 0o644, append(data, '\n')}) {
		path := filepath.Join("dist", "npm", dir, filepath.FromSlash(f.name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.data, os.FileMode(f.mode)); err != nil {
			return err
		}
	}
	return nil
}

var formulaText = template.Must(template.New("").Parse(`# Written by the release of {{.Repo}}. Changes made here are lost.
class Factbed < Formula
  desc "{{.Description}}"
  homepage "https://factbed.io"
  version "{{.Version}}"
  license "MIT"

  on_macos do
    on_arm do
      url "{{.Repo}}/releases/download/v{{.Version}}/factbed_{{.Version}}_darwin_arm64.tar.gz"
      sha256 "{{.Sums.darwin_arm64}}"
    end
    on_intel do
      url "{{.Repo}}/releases/download/v{{.Version}}/factbed_{{.Version}}_darwin_amd64.tar.gz"
      sha256 "{{.Sums.darwin_amd64}}"
    end
  end

  on_linux do
    on_arm do
      url "{{.Repo}}/releases/download/v{{.Version}}/factbed_{{.Version}}_linux_arm64.tar.gz"
      sha256 "{{.Sums.linux_arm64}}"
    end
    on_intel do
      url "{{.Repo}}/releases/download/v{{.Version}}/factbed_{{.Version}}_linux_amd64.tar.gz"
      sha256 "{{.Sums.linux_amd64}}"
    end
  end

  def install
    bin.install "factbed"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/factbed version")
  end
end
`))

func formula(version string, sums map[string]string) error {
	var buf bytes.Buffer
	if err := formulaText.Execute(&buf, map[string]any{
		"Repo": repo, "Description": description, "Version": version, "Sums": sums,
	}); err != nil {
		return err
	}
	return os.WriteFile("dist/factbed.rb", buf.Bytes(), 0o644)
}
