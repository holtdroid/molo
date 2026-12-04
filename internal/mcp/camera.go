package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/widgets"
)

// MaxCameraImage caps a picture an agent sends in a camera step; MCP
// requests stop at 4 MiB, and base64 adds a third.
const MaxCameraImage = 2 << 20

var cameraImageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

type cameraFeed struct {
	source      contract.CameraSource
	data        []byte
	contentType string
	name        string
	label       string
}

func parseCamera(v any) (*cameraFeed, error) {
	switch cv := v.(type) {
	case string:
		switch strings.ToLower(strings.TrimSpace(cv)) {
		case "off", "bars":
			return &cameraFeed{source: contract.CameraBars, label: "test card"}, nil
		case "black":
			return &cameraFeed{source: contract.CameraBlack, label: "no picture"}, nil
		}
	case map[string]any:
		for k := range cv {
			if k != "code" && k != "image" && k != "name" {
				return nil, fmt.Errorf("camera does not take %q", k)
			}
		}
		code, hasCode := cv["code"].(map[string]any)
		img, hasImage := cv["image"].(string)
		switch {
		case hasCode == hasImage:
			return nil, errors.New(`camera takes one of {"code": {format, text}} or {"image": "<base64>"}`)
		case hasCode:
			return cameraCode(code)
		default:
			return cameraImage(img, str(cv["name"]))
		}
	}
	return nil, errors.New(`camera is "off", "black", {"code": {format, text, ecLevel?}} or {"image": "<base64 PNG or JPEG>", "name"?}`)
}

func cameraCode(m map[string]any) (*cameraFeed, error) {
	format, text := strings.ToLower(str(m["format"])), str(m["text"])
	if format == "" {
		format = string(widgets.FormatQR)
	}
	for k := range m {
		if k != "format" && k != "text" && k != "ecLevel" {
			return nil, fmt.Errorf("camera code does not take %q", k)
		}
	}
	data, err := widgets.CodePNG(widgets.Format(format), text, strings.ToUpper(str(m["ecLevel"])))
	if err != nil {
		return nil, fmt.Errorf("camera code: %w (formats: %s)", err, strings.Join(widgets.FormatNames(), ", "))
	}
	return &cameraFeed{data: data, contentType: "image/png", name: format + ".png", label: "code " + format}, nil
}

func cameraImage(raw, name string) (*cameraFeed, error) {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, ";base64,"); strings.HasPrefix(raw, "data:") && i > 0 {
		raw = raw[i+len(";base64,"):]
	}
	if base64.StdEncoding.DecodedLen(len(raw)) > MaxCameraImage+3 {
		return nil, fmt.Errorf("camera image: at most %d bytes", MaxCameraImage)
	}
	var data []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if data, err = enc.DecodeString(raw); err == nil {
			break
		}
	}
	switch {
	case err != nil || len(data) == 0:
		return nil, errors.New("camera image: not base64")
	case len(data) > MaxCameraImage:
		return nil, fmt.Errorf("camera image: at most %d bytes", MaxCameraImage)
	}
	ct := http.DetectContentType(data)
	if !slices.Contains(cameraImageTypes, ct) {
		return nil, fmt.Errorf("camera image: PNG, JPEG, GIF or WebP, not %s", ct)
	}
	if name == "" || len(name) > 100 {
		name = "image." + strings.TrimPrefix(ct, "image/")
	}
	return &cameraFeed{data: data, contentType: ct, name: name, label: fmt.Sprintf("image %d KB", (len(data)+1023)/1024)}, nil
}

func (r *run) camera(ctx context.Context, f *cameraFeed) error {
	var c contract.Camera
	var err error
	if f.source != "" {
		c, err = r.a.SetCamera(ctx, contract.SetCamera{Source: f.source})
	} else {
		c, err = r.a.UploadCamera(ctx, contract.CameraUpload{File: f.name, ContentType: f.contentType}, bytes.NewReader(f.data))
	}
	switch {
	case errors.Is(err, contract.ErrUnsupported), err == nil && !c.Available:
		return errors.New("this device has no camera: it needs an image with Holtdroid's camera HAL (Android 13 to 15)")
	case err != nil:
		return fmt.Errorf("camera: %w", err)
	}
	return nil
}
