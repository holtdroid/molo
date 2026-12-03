// Package codes reads QR codes and barcodes off a device screenshot and
// lists the image-like nodes of the UI tree.
package codes

import (
	"cmp"
	"slices"
	"strings"

	"github.com/holtdroid/holtdroid/contract"
)

type Bounds struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (b Bounds) area() int { return b.W * b.H }

func (b Bounds) contains(x, y int) bool {
	return x >= b.X && y >= b.Y && x < b.X+b.W && y < b.Y+b.H
}

type Image struct {
	Ref    string `json:"ref,omitempty"`
	Class  string `json:"class"`
	ID     string `json:"id,omitempty"`
	Desc   string `json:"desc,omitempty"`
	Bounds Bounds `json:"bounds"`
}

const (
	maxImages      = 30
	emptyLeafShare = 0.02
)

// Images lists ImageView-like nodes and empty leaves covering at least 2% of
// the screen, largest first.
func Images(h contract.UIHierarchy) []Image {
	screenW, screenH := ScreenSize(h)
	screen := screenW * screenH
	refs := map[int]string{}
	for _, n := range contract.CompactUINodes(h) {
		refs[n.RawIndex] = n.Ref
	}
	children := make([]int, len(h.Nodes))
	for _, n := range h.Nodes {
		if n.Parent >= 0 && n.Parent < len(children) {
			children[n.Parent]++
		}
	}
	out := []Image{}
	for i, n := range h.Nodes {
		if n.W <= 0 || n.H <= 0 || n.Package == "com.android.systemui" {
			continue
		}
		imageClass := strings.Contains(n.Class, "Image")
		emptyLeaf := children[i] == 0 && n.Text == "" && n.Parent >= 0 && !strings.Contains(n.Class, "EditText") &&
			screen > 0 && float64(n.W*n.H) >= emptyLeafShare*float64(screen)
		if !imageClass && !emptyLeaf {
			continue
		}
		out = append(out, Image{
			Ref: refs[i], Class: shortClass(n.Class), ID: shortID(n.ResourceID, n.Package), Desc: n.Description,
			Bounds: Bounds{n.X, n.Y, n.W, n.H},
		})
	}
	slices.SortStableFunc(out, func(a, b Image) int { return cmp.Compare(b.Bounds.area(), a.Bounds.area()) })
	if len(out) > maxImages {
		out = out[:maxImages]
	}
	return out
}

// ScreenSize is the extent of the tree's window roots in device pixels.
func ScreenSize(h contract.UIHierarchy) (int, int) {
	w, ht := 0, 0
	for _, n := range h.Nodes {
		if n.Parent < 0 {
			w, ht = max(w, n.X+n.W), max(ht, n.Y+n.H)
		}
	}
	return w, ht
}

func shortClass(c string) string {
	if _, after, ok := strings.CutLast(c, "."); ok {
		return after
	}
	return c
}

func shortID(id, pkg string) string {
	if s, ok := strings.CutPrefix(id, pkg+":id/"); ok {
		return s
	}
	return id
}
