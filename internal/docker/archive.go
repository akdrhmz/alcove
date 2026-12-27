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
	maxSymlinkDepth = 2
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

// resolveContainerSymlink resolves linkname relative to baseDir while rejecting
// relative traversals that would escape the container root ("/").
func resolveContainerSymlink(baseDir, linkname string) (string, bool) {
	if linkname == "" || strings.ContainsRune(linkname, 0) {
		return "", false
	}
	var stack []string
	if !strings.HasPrefix(linkname, "/") {
		for _, part := range strings.Split(path.Clean(baseDir), "/") {
			if part != "" && part != "." {
				stack = append(stack, part)
			}
		}
	}
	for _, part := range strings.Split(linkname, "/") {
		switch part {
		case "", ".":
			continue
		case "..":
			if len(stack) == 0 {
				return "", false
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, part)
		}
	}
	if len(stack) == 0 {
		return "", false
	}
	resolved := "/" + strings.Join(stack, "/")
	if !validContainerPath(resolved) {
		return "", false
	}
	return resolved, true
}

func cleanArchiveRelPath(tarName, targetDir string) (string, bool) {
	cleaned := path.Clean(strings.TrimPrefix(tarName, "./"))
	if cleaned == "" || cleaned == "." || cleaned == "/" || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	base := path.Base(path.Clean(targetDir))
	if cleaned == base {
		return "", false
	}
	if strings.HasPrefix(cleaned, base+"/") {
		cleaned = strings.TrimPrefix(cleaned, base+"/")
	}
	cleaned = path.Clean(cleaned)
	if cleaned == "" || cleaned == "." || cleaned == "/" || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

// readContainerArchive streams one path from the container filesystem through
// the Docker archive endpoint. Regular files and bounded symlinks are returned.
func (c *Client) readContainerArchive(ctx context.Context, id, target string, dir bool) (map[string][]byte, error) {
	seen := map[string]bool{path.Clean(target): true}
	return c.readContainerArchiveDepth(ctx, id, target, dir, 0, seen)
}

func (c *Client) readContainerArchiveDepth(ctx context.Context, id, target string, dir bool, depth int, seen map[string]bool) (map[string][]byte, error) {
	if c.demoMode {
		return nil, errors.New("demo modunda konteyner dosyası okunamaz")
	}
	if !validContainerPath(target) {
		return nil, errors.New("geçersiz konteyner yolu")
	}
	cleanTarget := path.Clean(target)
	resp, err := c.do(ctx, "GET", "/containers/"+url.PathEscape(id)+"/archive?path="+url.QueryEscape(cleanTarget), nil)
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
	type pendingLink struct {
		key    string
		target string
	}
	var symlinks []pendingLink
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, err
		}
		if hdr.Typeflag == tar.TypeSymlink {
			if depth >= maxSymlinkDepth {
				continue
			}
			var key, baseDir string
			if dir {
				rel, ok := cleanArchiveRelPath(hdr.Name, cleanTarget)
				if !ok {
					continue
				}
				key = rel
				baseDir = path.Dir(path.Join(cleanTarget, rel))
			} else {
				key = path.Base(hdr.Name)
				baseDir = path.Dir(cleanTarget)
			}
			resolved, ok := resolveContainerSymlink(baseDir, hdr.Linkname)
			if !ok || seen[resolved] {
				continue
			}
			symlinks = append(symlinks, pendingLink{key: key, target: resolved})
			if !dir {
				break
			}
			continue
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
		if dir {
			rel, ok := cleanArchiveRelPath(hdr.Name, cleanTarget)
			if !ok {
				continue
			}
			out[rel] = data
		} else {
			out[path.Base(hdr.Name)] = data
			return out, nil
		}
	}
	for _, sl := range symlinks {
		branchSeen := make(map[string]bool, len(seen)+1)
		for k, v := range seen {
			branchSeen[k] = v
		}
		branchSeen[sl.target] = true
		files, err := c.readContainerArchiveDepth(ctx, id, sl.target, false, depth+1, branchSeen)
		if err != nil {
			continue
		}
		for _, data := range files {
			out[sl.key] = data
			break
		}
		if !dir && len(out) > 0 {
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
