package scripthost

import (
	"slices"
	"strings"
	"testing"

	"github.com/dop251/goja"
)

func TestBindingsMatchTable(t *testing.T) {
	vm := goja.New()
	if err := vm.Set("__molo_call", func(string, goja.Value) goja.Value { return goja.Undefined() }); err != nil {
		t.Fatal(err)
	}
	before := map[string]bool{}
	for _, k := range vm.GlobalObject().Keys() {
		before[k] = true
	}
	if _, err := vm.RunString(prelude()); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, k := range vm.GlobalObject().Keys() {
		if before[k] {
			continue
		}
		v := vm.Get(k)
		if _, ok := goja.AssertFunction(v); ok {
			got = append(got, k)
			continue
		}
		obj := v.ToObject(vm)
		for _, m := range obj.Keys() {
			if _, ok := goja.AssertFunction(obj.Get(m)); !ok {
				t.Errorf("%s.%s is not a function", k, m)
			}
			got = append(got, k+"."+m)
		}
	}
	var want []string
	for _, b := range API {
		want = append(want, b.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("goja globals %v, table %v", got, want)
	}
	if v := vm.Get("__molo_call"); v != nil && !goja.IsUndefined(v) {
		t.Fatal("__molo_call stays reachable from scripts")
	}
	dts := DTS()
	for _, b := range API {
		_, name, nested := strings.Cut(b.Name, ".")
		if !nested {
			name = "declare function " + b.Name
		}
		if !strings.Contains(dts, name+b.TS) {
			t.Errorf("molo.d.ts lacks %s", b.Name)
		}
	}
}
