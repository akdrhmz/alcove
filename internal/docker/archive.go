package docker

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
)

const (
	maxArchiveBytes = 4 << 20
	maxConfigFile   = 512 << 10
)

func validContainerPath(p string) bool {
	if p == "" || !strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}

// readContainerArchive streams one path from the container filesystem through
// the Docker archive endpoint. Only regular files are returned.
func (c *Client) readContainerArchive(ctx context.Context, id, target string, dir bool) (map[string][]byte, error) {
	if c.demoMode {
		return nil, errors.New("demo modunda konteyner dosyası okunamaz")
	}
	if !validContainerPath(target) {
		return nil, errors.New("geçersiz konteyner yolu")
	}
	resp, err := c.do(ctx, "GET", "/containers/"+url.PathEscape(id)+"/archive?path="+url.QueryEscape(target), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
		return nil, fmt.Errorf("docker arşiv %s: %s (%s)", target, resp.Status, strings.TrimSpace(string(msg)))
	}
	tr := tar.NewReader(io.LimitReader(resp.Body, maxArchiveBytes))
	out := make(map[string][]byte)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Size < 0 || hdr.Size > maxConfigFile {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(tr, maxConfigFile+1))
		if err != nil {
			return out, err
		}
		if len(data) > maxConfigFile {
			continue
		}
		name := path.Base(hdr.Name)
		if dir {
			if hdr.Name == "" || name == "." || name == "/" {
				continue
			}
			out[name] = data
		} else {
			out[name] = data
			return out, nil
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("docker arşiv %s: dosya bulunamadı", target)
	}
	return out, nil
}

// ReadContainerFile returns the contents of a single regular file inside a
// running container. Paths are server-controlled, never user input.
func (c *Client) ReadContainerFile(ctx context.Context, id, filePath string) ([]byte, error) {
	files, err := c.readContainerArchive(ctx, id, filePath, false)
	if err != nil {
		return nil, err
	}
	for _, data := range files {
		return data, nil
	}
	return nil, errors.New("dosya bulunamadı")
}

// ReadContainerDir returns regular files directly inside a container directory.
func (c *Client) ReadContainerDir(ctx context.Context, id, dirPath string) (map[string][]byte, error) {
	return c.readContainerArchive(ctx, id, dirPath, true)
}
