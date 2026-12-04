package home

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/holtdroid/holtdroid/contract"

	"github.com/holtdroid/molo/internal/db"
)

const stateOut = `RootTask id=10 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 ?mcc0mnc [en_US] winConfig={ mWindowingMode=fullscreen mActivityType=standard mAlwaysOnTop=undefined} s.8}
  taskId=10: com.android.deskclock/com.android.deskclock.DeskClock bounds=[0,0][360,640] userId=0 visible=true topActivity=ComponentInfo{com.android.deskclock/com.android.deskclock.DeskClock}
RootTask id=9 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 winConfig={ mActivityType=standard } s.8}
  taskId=9: com.android.settings/com.android.settings.Settings bounds=[0,0][360,640] userId=0 visible=false topActivity=ComponentInfo{com.android.settings/com.android.settings.Settings}
RootTask id=1 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 winConfig={ mActivityType=home } s.8}
  taskId=6: com.android.launcher3/com.android.launcher3.uioverrides.QuickstepLauncher bounds=[0,0][360,640] userId=0 visible=false topActivity=ComponentInfo{molo.home/android.app.Activity}
  taskId=7: molo.home/android.app.Activity bounds=[0,0][360,640] userId=0 visible=false topActivity=ComponentInfo{molo.home/android.app.Activity}
RootTask id=2 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 winConfig={ mActivityType=undefined } s.8}
  taskId=3: unknown bounds=[0,0][360,640] userId=0 visible=false
`

func TestParseState(t *testing.T) {
	got := ParseState(stateOut)
	want := LauncherState{Foreground: "com.android.deskclock", Tasks: []LauncherTask{
		{ID: 10, Package: "com.android.deskclock", Visible: true},
		{ID: 9, Package: "com.android.settings"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseState = %+v, want %+v", got, want)
	}
	home := ParseState(`RootTask id=1 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 winConfig={ mActivityType=home } s.8}
  taskId=6: com.android.launcher3/com.android.launcher3.uioverrides.QuickstepLauncher bounds=[0,0][360,640] userId=0 visible=true topActivity=ComponentInfo{molo.home/android.app.Activity}
RootTask id=9 bounds=[0,0][360,640] displayId=0 userId=0
 configuration={1.0 winConfig={ mActivityType=standard } s.8}
  taskId=9: com.android.settings/com.android.settings.Settings bounds=[0,0][360,640] userId=0 visible=false topActivity=ComponentInfo{com.android.settings/com.android.settings.Settings}
`)
	if !home.Home || home.Foreground != Package || len(home.Tasks) != 1 || home.Tasks[0].Visible {
		t.Fatalf("home in front: %+v", home)
	}
	if st := ParseState(""); st.Home || st.Foreground != "" || st.Tasks == nil {
		t.Fatalf("empty output: %+v", st)
	}
}

func TestParseLaunchables(t *testing.T) {
	out := `7 activities found:
  Activity #0:
    priority=0 preferredOrder=0 match=0x108000 specificIndex=-1 isDefault=true
    com.android.calendar/.AllInOneActivity
  Activity #1:
    com.android.camera2/com.android.camera.CameraLauncher
  Activity #2:
    com.android.calendar/.Other
    molo.home/android.app.Activity
    com.example.bad;reboot/.X
    com.android.documentsui/.LauncherActivity
`
	want := []string{"com.android.calendar", "com.android.camera2", "com.android.documentsui"}
	if got := ParseLaunchables(out); !slices.Equal(got, want) {
		t.Fatalf("ParseLaunchables = %v, want %v", got, want)
	}
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name string
		l    LauncherLayout
		ok   bool
	}{
		{"empty", LauncherLayout{}, true},
		{"sections", LauncherLayout{Sections: []LauncherSection{{Name: " Work  stuff ", Packages: []string{"a.b", "a.b", "c.d"}}, {Name: "Pinned"}}}, true},
		{"no name", LauncherLayout{Sections: []LauncherSection{{Name: "  "}}}, false},
		{"same name", LauncherLayout{Sections: []LauncherSection{{Name: "Work"}, {Name: "work"}}}, false},
		{"long name", LauncherLayout{Sections: []LauncherSection{{Name: strings.Repeat("x", 41)}}}, false},
		{"bad package", LauncherLayout{Sections: []LauncherSection{{Name: "A", Packages: []string{"rm -rf"}}}}, false},
		{"bad rule", LauncherLayout{NewApps: "top"}, false},
		{"too many", LauncherLayout{Sections: make([]LauncherSection, 25)}, false},
	}
	for _, tt := range tests {
		err := tt.l.Check()
		if (err == nil) != tt.ok {
			t.Errorf("%s: Check = %v, want ok=%v", tt.name, err, tt.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v is not ErrInvalid", tt.name, err)
		}
	}
	l := LauncherLayout{Sections: []LauncherSection{{Name: " Work  stuff ", Packages: []string{"a.b", "a.b", "c.d"}}}}
	_ = l.Check()
	if l.Sections[0].Name != "Work stuff" || !slices.Equal(l.Sections[0].Packages, []string{"a.b", "c.d"}) || l.NewApps != NewAppsSection {
		t.Fatalf("normalized: %+v", l)
	}
}

func TestGroups(t *testing.T) {
	labels := map[string]string{"com.example.chat": "Chatterly", "com.example.notes": "notewise", "com.android.settings": "Settings"}
	launchable := []string{"com.android.settings", "com.example.chat", "com.example.notes", "com.example.shop", Package, "com.android.launcher3"}
	l := LauncherLayout{
		Sections: []LauncherSection{{Name: "Pinned", Packages: []string{"com.example.chat", "com.example.gone"}}, {Name: "Empty", Packages: []string{}}},
		NewApps:  NewAppsSection,
		Known:    []string{"com.android.settings", "com.example.notes"},
	}
	got := Groups(l, launchable, labels)
	want := []LauncherGroup{
		{Name: "New", Kind: "new", Apps: []LauncherApp{{Package: "com.example.shop", Label: "Shop", New: true}}},
		{Name: "Pinned", Kind: "section", Apps: []LauncherApp{{Package: "com.example.chat", Label: "Chatterly"}}},
		{Name: "Empty", Kind: "section", Apps: []LauncherApp{}},
		{Name: "Everything else", Kind: "rest", Apps: []LauncherApp{{Package: "com.example.notes", Label: "notewise"}, {Package: "com.android.settings", Label: "Settings"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Groups =\n%+v\nwant\n%+v", got, want)
	}

	l.NewApps = NewAppsAZ
	got = Groups(l, launchable, labels)
	if got[0].Kind != "section" || len(got[len(got)-1].Apps) != 3 {
		t.Fatalf("az rule: %+v", got)
	}
	if got := Groups(LauncherLayout{}, nil, nil); len(got) != 1 || got[0].Kind != "rest" || got[0].Apps == nil {
		t.Fatalf("nothing installed: %+v", got)
	}
}

func TestFallback(t *testing.T) {
	for in, want := range map[string]string{"com.example.notes": "Notes", "a.b": "B", "a.": "a.", "com.android.deskclock": "Clock", "dev.example.my_app": "My app"} {
		if got := Fallback(in); got != want {
			t.Errorf("Fallback(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	d, err := db.OpenMemory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	s := &Store{DB: d}
	l, ok, err := s.Get(ctx, "dev1")
	if err != nil || ok || l.Version != 0 || l.NewApps != NewAppsSection || l.Sections == nil {
		t.Fatalf("Get before any layout = %+v, %v, %v", l, ok, err)
	}
	if err := s.Know(ctx, "dev1", "a.b"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ = s.Get(ctx, "dev1"); ok {
		t.Fatal("Know before Seed made a layout")
	}
	if err := s.Seed(ctx, "dev1", "a.b"); err != nil {
		t.Fatal(err)
	}
	if err := s.Seed(ctx, "dev1", "x.y"); err != nil {
		t.Fatal(err)
	}
	if err := s.Know(ctx, "dev1", "c.d"); err != nil {
		t.Fatal(err)
	}
	l, ok, _ = s.Get(ctx, "dev1")
	if !ok || l.Version != 2 || !slices.Equal(l.Known, []string{"a.b", "c.d"}) {
		t.Fatalf("after Seed and Know = %+v", l)
	}
	if err := s.Know(ctx, "dev1", "a.b"); err != nil {
		t.Fatal(err)
	}
	if l, _, _ = s.Get(ctx, "dev1"); l.Version != 2 {
		t.Fatalf("knowing a known package bumped the version: %+v", l)
	}
	if err := s.Seed(ctx, "dev2"); err != nil {
		t.Fatal(err)
	}
	if l, ok, _ := s.Get(ctx, "dev2"); !ok || !l.Seeded() {
		t.Fatalf("seeding a device with no apps = %+v %v", l, ok)
	}
	v, err := s.Put(ctx, "dev1", LauncherLayout{Version: 2, Sections: []LauncherSection{{Name: "Work", Packages: []string{"a.b"}}}})
	if err != nil || v != 3 {
		t.Fatalf("Put = %d, %v", v, err)
	}
	l, _, _ = s.Get(ctx, "dev1")
	if len(l.Sections) != 1 || !slices.Equal(l.Known, []string{"a.b", "c.d"}) {
		t.Fatalf("Put lost known packages or sections: %+v", l)
	}
	if _, err := s.Put(ctx, "dev1", LauncherLayout{Version: 2}); !errors.Is(err, ErrStale) {
		t.Fatalf("stale Put = %v", err)
	}
	if _, err := s.Put(ctx, "dev1", LauncherLayout{Version: 3, Sections: []LauncherSection{{Name: ""}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid Put = %v", err)
	}
	if err := s.Delete(ctx, "dev1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Get(ctx, "dev1"); ok {
		t.Fatal("layout survived Delete")
	}
}

type fakeDevice struct {
	cmds     []string
	version  int64
	holder   string
	installs int
}

func (f *fakeDevice) ADBRun(_ context.Context, in contract.ADBRunRequest) (contract.ADBRunResult, error) {
	f.cmds = append(f.cmds, in.Cmd)
	switch {
	case strings.HasPrefix(in.Cmd, "pm list packages"):
		if f.version == 0 {
			return contract.ADBRunResult{}, nil
		}
		return contract.ADBRunResult{Output: "package:molo.home versionCode:" + strconv.FormatInt(f.version, 10) + "\n"}, nil
	case strings.HasPrefix(in.Cmd, "cmd role get-role-holders"):
		return contract.ADBRunResult{Output: f.holder + "\n"}, nil
	case strings.HasPrefix(in.Cmd, "cmd role add-role-holder"):
		f.holder = Package
	case strings.HasPrefix(in.Cmd, "pm uninstall"):
		f.version = 0
		return contract.ADBRunResult{Output: "Success\n"}, nil
	}
	return contract.ADBRunResult{}, nil
}

func (f *fakeDevice) install(_ context.Context, _ string, _ *http.Client, apk *bytes.Reader, size int64) error {
	if size != int64(len(APK)) || apk.Len() != len(APK) {
		return errors.New("wrong build")
	}
	f.installs++
	f.version = VersionCode
	return nil
}

func TestEnsure(t *testing.T) {
	ctx := context.Background()
	f := &fakeDevice{holder: "com.android.launcher3"}
	changed, err := Ensure(ctx, f, f.install, "http://agent")
	if err != nil || !changed || f.installs != 1 || f.holder != Package || f.cmds[len(f.cmds)-1] != "am start -a android.intent.action.MAIN -c android.intent.category.HOME" {
		t.Fatalf("first Ensure = %v, %v; %+v", changed, err, f)
	}
	f.cmds = nil
	changed, err = Ensure(ctx, f, f.install, "http://agent")
	if err != nil || changed || f.installs != 1 || len(f.cmds) != 2 {
		t.Fatalf("second Ensure = %v, %v; %v", changed, err, f.cmds)
	}

	if len(APK) == 0 || !bytes.HasPrefix(APK, []byte("PK")) {
		t.Fatal("molo-home.apk is not embedded")
	}
}
