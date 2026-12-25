package bulk

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2/storage"

	adminfiles "noduno/internal/admin/files"
	adminplatform "noduno/internal/admin/platform"
	"noduno/pkg/client"
	"noduno/pkg/protocol"
)

func bulkFilesUpload(ctx context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	local := p["local"]
	src, size, name, closeSource, err := openBulkSource(local)
	if err != nil {
		return "", err
	}
	defer closeSource()
	dst := adminfiles.RemoteJoin(p["dest_dir"], name)
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	go func() { <-ctx.Done(); _ = st.Close() }()
	transfer := protocol.NewID()
	if _, err := st.UploadFile(src, protocol.FilesFrame{Op: "upload", Path: dst, Total: size, Transfer: transfer, Offset: -1}, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("Uploaded %s (%s)", dst, adminfiles.TransferSize(size)), nil
}

func bulkFilesDownload(ctx context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	go func() { <-ctx.Done(); _ = st.Close() }()
	base := filepath.Base(strings.ReplaceAll(p["remote"], `\`, "/"))
	name := filepath.Base(fmt.Sprintf("%s_%s", d.Host, base))
	if adminplatform.BrowserServer() != "" {
		var verified bytes.Buffer
		stats, err := st.DownloadTo(&verified, protocol.FilesFrame{Op: "download", Path: p["remote"]}, adminplatform.BrowserDownloadLimit, nil)
		if err != nil {
			return "", err
		}
		uri, err := storage.ParseURI((&url.URL{Scheme: "webfile", Path: "/" + name}).String())
		if err != nil {
			return "", err
		}
		out, err := storage.Writer(uri)
		if err != nil {
			return "", err
		}
		if _, err := verified.WriteTo(out); err != nil {
			return "", err
		}
		if err := out.Close(); err != nil {
			return "", err
		}
		return fmt.Sprintf("Requested browser download for %s (%s)", name, adminfiles.TransferSize(stats.Bytes)), nil
	}
	outPath := filepath.Join(p["local_dir"], fmt.Sprintf("%s_%s", d.Host, base))
	outFile, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer outFile.Close()
	stats, err := st.DownloadFile(outFile, protocol.FilesFrame{Op: "download", Path: p["remote"]}, nil)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved %s (%s)", outPath, adminfiles.TransferSize(stats.Bytes)), nil
}

func bulkFilesList(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.WriteJSON(protocol.FilesFrame{Op: "list", Path: p["path"]}); err != nil {
		return "", err
	}
	var names []string
	for {
		var r protocol.FilesFrame
		if err := st.ReadJSON(&r); err != nil {
			return "", err
		}
		if r.Error != "" {
			return "", fmt.Errorf("%s", r.Error)
		}
		for _, e := range r.Entries {
			names = append(names, e.Name)
		}
		if r.Done {
			return fmt.Sprintf("%d item(s): %s", len(names), strings.Join(names[:min(20, len(names))], ", ")), nil
		}
	}
}

func bulkFilesCopy(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.WriteJSON(protocol.FilesFrame{Op: "copy", Path: p["src"], Destination: p["dst"]}); err != nil {
		return "", err
	}
	var r protocol.FilesFrame
	if err := st.ReadJSON(&r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", fmt.Errorf("%s", r.Error)
	}
	return "Copied to " + p["dst"], nil
}

func bulkFilesMove(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.WriteJSON(protocol.FilesFrame{Op: "move", Path: p["src"], Destination: p["dst"]}); err != nil {
		return "", err
	}
	var r protocol.FilesFrame
	if err := st.ReadJSON(&r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", fmt.Errorf("%s", r.Error)
	}
	return "Moved to " + p["dst"], nil
}

func bulkFilesMkdir(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.WriteJSON(protocol.FilesFrame{Op: "mkdir", Path: p["path"]}); err != nil {
		return "", err
	}
	var r protocol.FilesFrame
	if err := st.ReadJSON(&r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", fmt.Errorf("%s", r.Error)
	}
	return "Created " + p["path"], nil
}

func bulkFilesDelete(_ context.Context, b *Handler, d protocol.Device, p map[string]string) (string, error) {
	st, err := b.API.OpenSession(d.ID, "files")
	if err != nil {
		return "", err
	}
	defer st.Close()
	if err := st.WriteJSON(protocol.FilesFrame{Op: "delete", Paths: []string{p["path"]}}); err != nil {
		return "", err
	}
	var r protocol.FilesFrame
	if err := st.ReadJSON(&r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", fmt.Errorf("%s", r.Error)
	}
	return "Deleted " + p["path"], nil
}

func openBulkSource(local string) (client.FileSource, int64, string, func() error, error) {
	if adminplatform.BrowserServer() != "" {
		uri, err := storage.ParseURI(local)
		if err != nil {
			return nil, 0, "", nil, err
		}
		src, size, closeSource, err := adminplatform.OpenBrowserFile(uri)
		return src, size, uri.Name(), closeSource, err
	}
	src, err := os.Open(local)
	if err != nil {
		return nil, 0, "", nil, err
	}
	stat, err := src.Stat()
	if err != nil {
		src.Close()
		return nil, 0, "", nil, err
	}
	if stat.IsDir() {
		src.Close()
		return nil, 0, "", nil, fmt.Errorf("select a file, not a directory")
	}
	return src, stat.Size(), filepath.Base(local), src.Close, nil
}
