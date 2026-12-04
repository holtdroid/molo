package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/devices"
)

const defaultMaxSnapshotImport = 16 << 30

func (s *Server) registerSnapshotIO(api huma.API, mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/devices/{id}/snapshots/{snapshot}/export", s.exportSnapshot)
	mux.HandleFunc("POST /api/v1/devices/{id}/snapshots/import", s.importSnapshot)
	s.documentSnapshotIO(api)
}

func (s *Server) maxSnapshotImport() int64 {
	if s.opts.MaxSnapshotImport > 0 {
		return s.opts.MaxSnapshotImport
	}
	return defaultMaxSnapshotImport
}

func (s *Server) exportSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, err := s.recentSession(ctx); err != nil {
		writeError(w, err)
		return
	}
	id, snap := r.PathValue("id"), r.PathValue("snapshot")
	if r.Method == http.MethodHead {
		if _, err := s.opts.Devices.FindSnapshot(ctx, id, snap); err != nil {
			writeError(w, deviceError(err))
			return
		}
		w.Header().Set("Content-Type", contract.SnapshotArchiveType)
		w.WriteHeader(http.StatusOK)
		return
	}
	rc, info, err := s.opts.Devices.ExportSnapshot(ctx, id, snap)
	if err != nil {
		writeError(w, deviceError(err))
		return
	}
	defer rc.Close()
	h := w.Header()
	h.Set("Content-Type", contract.SnapshotArchiveType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archiveName(id, info)}))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, rc); err != nil {
		s.opts.Logger.Warn("snapshot download broke off", "device", id, "snapshot", snap, "err", err)
		panic(http.ErrAbortHandler)
	}
	s.opts.Logger.Info("snapshot downloaded", "device", id, "snapshot", snap)
}

func archiveName(device string, s devices.Snapshot) string {
	name := s.Label
	if name == "" {
		name = s.CreatedAt.UTC().Format("20060102-150405")
	}
	clean := strings.Trim(strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '-'
	}, name), "-.")
	if clean == "" {
		clean = "snapshot"
	}
	return fmt.Sprintf("molo-%s-%s.tar.zst", device, clean)
}

var errImportTooLarge = errors.New("the archive is larger than devices.maxImportMb")

type limitedBody struct {
	r    io.Reader
	left int64
	over bool
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.left <= 0 {
		var one [1]byte
		if n, _ := l.r.Read(one[:]); n > 0 {
			l.over = true
			return 0, errImportTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.r.Read(p)
	l.left -= int64(n)
	return n, err
}

func (s *Server) importSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if _, err := s.session(ctx); err != nil {
		writeError(w, err)
		return
	}
	id, label := r.PathValue("id"), strings.TrimSpace(r.URL.Query().Get("label"))
	if utf8.RuneCountInString(label) > devices.MaxSnapshotLabelLen {
		writeError(w, huma.Error422UnprocessableEntity(fmt.Sprintf("A label has at most %d characters.", devices.MaxSnapshotLabelLen)))
		return
	}
	max := s.maxSnapshotImport()
	if r.ContentLength > max {
		writeError(w, huma.Error413RequestEntityTooLarge(errImportTooLarge.Error()))
		return
	}
	body := &limitedBody{r: r.Body, left: max}
	snap, err := s.opts.Devices.ImportSnapshot(ctx, id, label, body)
	if body.over {
		writeError(w, huma.Error413RequestEntityTooLarge(errImportTooLarge.Error()))
		return
	}
	if err != nil {
		if errors.Is(err, devices.ErrInvalid) {
			err = huma.Error422UnprocessableEntity("This isn't a snapshot archive downloaded from Molo or holtdroid.")
		}
		writeError(w, deviceError(err))
		return
	}
	s.opts.Logger.Info("snapshot uploaded", "device", id, "snapshot", snap.ID, "bytes", snap.Size)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(snap)
}

func (s *Server) documentSnapshotIO(api huma.API) {
	oapi := api.OpenAPI()
	reg := oapi.Components.Schemas
	errSchema := reg.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")
	errResp := func(desc string) *huma.Response {
		return &huma.Response{Description: desc, Content: map[string]*huma.MediaType{"application/problem+json": {Schema: errSchema}}}
	}
	archive := map[string]*huma.MediaType{contract.SnapshotArchiveType: {Schema: &huma.Schema{Type: "string", Format: "binary"}}}
	str := &huma.Schema{Type: "string"}
	oapi.AddOperation(&huma.Operation{
		OperationID: "exportSnapshot", Method: http.MethodGet, Path: "/api/v1/devices/{id}/snapshots/{snapshot}/export", Tags: []string{"snapshots"},
		Security: signedIn, Summary: "Download a snapshot as a .tar.zst; needs a recent sign-in",
		Description: "Streams the provider's archive (a zstd-compressed tar starting with its manifest). HEAD checks the sign-in and the snapshot without copying. The device is busy until the download ends.",
		Parameters: []*huma.Param{
			{Name: "id", In: "path", Required: true, Schema: str},
			{Name: "snapshot", In: "path", Required: true, Schema: str},
		},
		Responses: map[string]*huma.Response{
			"200":     {Description: "The archive", Content: archive},
			"403":     errResp("Needs a recent sign-in"),
			"404":     errResp("No such device or snapshot"),
			"409":     errResp("Another snapshot operation runs on the device"),
			"default": errResp("Error"),
		},
	})
	oapi.AddOperation(&huma.Operation{
		OperationID: "importSnapshot", Method: http.MethodPost, Path: "/api/v1/devices/{id}/snapshots/import", Tags: []string{"snapshots"},
		Security: signedIn, Summary: "Upload a downloaded snapshot archive as a new snapshot of the device",
		Description: "The archive as the request body, streamed to the provider. Limited by devices.maxImportMb; the device keeps running.",
		Parameters: []*huma.Param{
			{Name: "id", In: "path", Required: true, Schema: str},
			{Name: "label", In: "query", Schema: &huma.Schema{Type: "string", MaxLength: new(devices.MaxSnapshotLabelLen)}, Description: "the new snapshot's label; empty keeps the archive's"},
		},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			contract.SnapshotArchiveType: {Schema: &huma.Schema{Type: "string", Format: "binary"}},
			"application/octet-stream":   {Schema: &huma.Schema{Type: "string", Format: "binary"}},
		}},
		Responses: map[string]*huma.Response{
			"201": {Description: "Uploaded", Content: map[string]*huma.MediaType{"application/json": {
				Schema: reg.Schema(reflect.TypeFor[devices.Snapshot](), true, ""),
			}}},
			"404":     errResp("No such device"),
			"409":     errResp("Another snapshot operation runs on the device"),
			"413":     errResp("The archive is larger than devices.maxImportMb or the provider's limit"),
			"422":     errResp("Not a snapshot archive"),
			"507":     errResp("The server is short of disk space"),
			"default": errResp("Error"),
		},
	})
}
