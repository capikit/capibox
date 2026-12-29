package ctl

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
)

func imageBuildCmd() *cobra.Command {
	var tag, file, recipe string
	var buildArgs []string
	var noCache bool
	cmd := &cobra.Command{
		Use:   "build -t NAME[:VERSION] [FOLDER]",
		Short: "Build an image from a folder with a Dockerfile or a recipe",
		Long: `Build an image on the server from a folder of this machine (the build
context, sent as an archive). The folder needs a Dockerfile, or pass one with
-f; --recipe takes capibox's YAML recipe instead ("capibox explain build"
lists its keys). The image is named local/NAME; containers and jobs use it so.
With a version it is named local/NAME:VERSION too, which stays when a newer
image is built.

A .dockerignore in the folder leaves out the files it lists.`,
		Example: `  capibox image build -t video-tools ./video
  capibox image build -t shop:1.5 ./shop
  capibox image build -t api -f deploy/Dockerfile --build-arg VERSION=1.2 .
  capibox image build -t tools --recipe tools.yaml`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if tag == "" {
				return errors.New("name the image with -t NAME")
			}
			name, version, _ := strings.Cut(strings.TrimPrefix(tag, "local/"), ":")
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			fields := map[string]string{"name": name}
			if version != "" && version != "latest" {
				fields["version"] = version
			}
			switch {
			case recipe != "":
				data, err := os.ReadFile(recipe)
				if err != nil {
					return err
				}
				fields["recipe"] = string(data)
			default:
				if file == "" {
					file = filepath.Join(dir, "Dockerfile")
				}
				data, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("no Dockerfile: %w (pass -f FILE or --recipe FILE)", err)
				}
				fields["dockerfile"] = string(data)
			}
			if len(buildArgs) > 0 {
				m := map[string]string{}
				for _, a := range buildArgs {
					k, v, ok := strings.Cut(a, "=")
					if !ok {
						v = os.Getenv(k)
					}
					m[k] = v
				}
				raw, _ := json.Marshal(m)
				fields["args"] = string(raw)
			}
			if noCache {
				fields["nocache"] = "1"
			}
			c, err := connect()
			if err != nil {
				return err
			}
			return c.Build(cmd.Context(), dir, recipe == "" || len(args) == 1, fields, os.Stdout)
		},
	}
	cmd.Flags().StringVarP(&tag, "tag", "t", "", "image name (becomes local/NAME), with a version or not")
	cmd.Flags().StringVarP(&file, "file", "f", "", "Dockerfile (default: FOLDER/Dockerfile)")
	cmd.Flags().StringVar(&recipe, "recipe", "", "capibox YAML recipe instead of a Dockerfile")
	cmd.Flags().StringArrayVar(&buildArgs, "build-arg", nil, "ARG value, `KEY=value` (repeat)")
	cmd.Flags().BoolVar(&noCache, "no-cache", false, "run every step again")
	return cmd
}

// Build sends a folder as build context with the form fields of
// POST /images/build (name, version, dockerfile or recipe, args, nocache) and
// writes the build's output to out as it goes.
func (c *Client) Build(ctx context.Context, dir string, withContext bool, fields map[string]string, out io.Writer) error {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			for k, v := range fields {
				if err := mw.WriteField(k, v); err != nil {
					return err
				}
			}
			if withContext {
				part, err := mw.CreateFormFile("context", "context.tar.gz")
				if err != nil {
					return err
				}
				if err := tarDir(dir, part); err != nil {
					return err
				}
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()
	resp, err := c.Stream(ctx, "POST", c.ws("/images/build"), pr, mw.FormDataContentType())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "result: "); ok {
			if msg, failed := strings.CutPrefix(rest, "error "); failed {
				return errors.New(msg)
			}
			return nil // the build's last line already said what was built
		}
		fmt.Fprintln(out, line)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("the build ended without a result (see the server log)")
}

// tarDir writes a folder as a gzip tar, leaving out what .dockerignore lists
// and .git.
func tarDir(dir string, w io.Writer) error {
	ignore := readIgnore(filepath.Join(dir, ".dockerignore"))
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == ".git" || ignored(ignore, rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		link := ""
		if info.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return err
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return nil // sockets and the like are left out
		}
		hdr.Name, hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = rel, 0, 0, "", ""
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(tw, f)
			f.Close()
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func readIgnore(file string) []string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var out []string
	for _, l := range strings.Split(string(data), "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "!") {
			continue
		}
		out = append(out, strings.Trim(filepath.ToSlash(l), "/"))
	}
	return out
}

// ignored matches a path, or any folder above it, against the patterns.
func ignored(patterns []string, rel string) bool {
	for _, pat := range patterns {
		for p := rel; p != "." && p != ""; p = filepath.ToSlash(filepath.Dir(p)) {
			if ok, _ := filepath.Match(pat, p); ok {
				return true
			}
			if pat == "**" || strings.HasPrefix(pat, "**/") && func() bool { ok, _ := filepath.Match(strings.TrimPrefix(pat, "**/"), filepath.Base(p)); return ok }() {
				return true
			}
		}
	}
	return false
}
