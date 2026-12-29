package supply

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"

	"github.com/capikit/capibox/internal/domain"
)

// archiveMaxFiles is how many files and folders one archive may hold.
const archiveMaxFiles = 200000

// Unpacked is what an archive left in a volume.
type Unpacked struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// UnpackVolume puts the files of an archive (.tar.gz) in a folder of a
// volume, making the folder when it is not there. The folder is emptied first,
// so it ends with exactly what the archive has. strip leaves out that many
// folders at the beginning of every path: an archive of a repository keeps
// everything under one of its own. A link that leads out of the folder is left
// out, and so is what is not a file, a folder or a link.
func (d *Desk) UnpackVolume(ctx context.Context, ws, volume, folder string, strip int, body io.Reader) (Unpacked, error) {
	var got Unpacked
	rel, err := CleanVolumePath(folder, true)
	if err != nil {
		return got, err
	}
	vol, err := d.volumeRoot(ctx, ws, volume, true)
	if err != nil {
		return got, err
	}
	defer vol.Close()
	gz, err := gzip.NewReader(body)
	if err != nil {
		return got, domain.Invalid("file", "this is not a .tar.gz archive")
	}
	if fi, err := vol.Lstat(rel); err == nil && !fi.IsDir() {
		return got, domain.Invalid("path", rel+" is not a folder")
	}
	if err := vol.MkdirAll(rel, 0o755); err != nil {
		return got, d.fileError(ctx, ws, volume, folderName(rel), err)
	}
	root, err := vol.OpenRoot(rel)
	if err == nil {
		defer root.Close()
		err = emptied(root)
	}
	if err != nil {
		return got, d.fileError(ctx, ws, volume, folderName(rel), err)
	}
	room, err := d.volumeRoom(ctx, ws, volume)
	if err != nil {
		return got, err
	}
	limit := d.BuildContextLimit()
	tr := tar.NewReader(gz)
	for entries := 0; ; entries++ {
		h, err := tr.Next()
		switch {
		case err == io.EOF:
			return got, nil
		case err != nil:
			return got, domain.Invalid("file", "the archive cannot be read to its end: "+err.Error())
		case ctx.Err() != nil:
			return got, ctx.Err()
		case entries >= archiveMaxFiles:
			return got, domain.Invalid("file", fmt.Sprintf("the archive has more than %d files", archiveMaxFiles))
		}
		name := stripped(h.Name, strip)
		if name == "" {
			continue
		}
		if h.Typeflag == tar.TypeReg {
			got.Bytes += h.Size
			switch {
			case h.Size < 0 || got.Bytes > limit:
				return got, domain.Invalid("file", fmt.Sprintf("its files add up to more than %d MB", limit>>20))
			case got.Bytes > room:
				return got, domain.Invalid("file", fmt.Sprintf("it does not fit: the volume has room for %d MB more", room>>20))
			}
			got.Files++
		}
		if err := unpackOne(root, name, h, tr); errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ENOSPC) {
			return got, d.fileError(ctx, ws, volume, folderName(rel), err)
		} else if err != nil {
			return got, domain.Invalid("file", name+": "+err.Error())
		}
	}
}

// emptied deletes what a folder has in it.
func emptied(root *os.Root) error {
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := root.RemoveAll(n); err != nil {
			return err
		}
	}
	return nil
}

// stripped is a path of an archive without its first folders; empty when
// nothing is left of it.
func stripped(name string, strip int) string {
	name = path.Clean("/" + name)[1:]
	for range strip {
		_, rest, more := strings.Cut(name, "/")
		if !more {
			return ""
		}
		name = rest
	}
	return name
}

// unpackOne writes one entry of an archive. root keeps every write inside the
// folder, also through links the archive itself made.
func unpackOne(root *os.Root, name string, h *tar.Header, content io.Reader) error {
	if h.Typeflag == tar.TypeDir {
		return root.MkdirAll(name, 0o755)
	}
	if d := path.Dir(name); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	switch h.Typeflag {
	case tar.TypeReg:
		mode := os.FileMode(0o644)
		if h.Mode&0o111 != 0 {
			mode = 0o755
		}
		_ = root.Remove(name) // a second entry of the same name takes its place, also over a link
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, content)
		return errors.Join(err, f.Close())
	case tar.TypeSymlink:
		to := path.Join(path.Dir(name), h.Linkname)
		if path.IsAbs(h.Linkname) || to == ".." || strings.HasPrefix(to, "../") {
			return nil
		}
		_ = root.Remove(name)
		return root.Symlink(h.Linkname, name)
	}
	return nil
}
