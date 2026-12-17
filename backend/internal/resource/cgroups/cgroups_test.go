package cgroups

import (
	"os"
	"path/filepath"
	"testing"
)

func fakeRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cgroup.controllers"), []byte("cpu memory io pids\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.subtree_control"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestStatusAndCreate(t *testing.T) {
	root := fakeRoot(t)
	m := New(root, "lrm-test-")
	st := m.Status()
	if !st.Enabled || st.Version != 2 || !st.CanManage {
		t.Fatalf("unexpected status: %+v", st)
	}

	name, err := m.Create("demo")
	if err != nil {
		t.Fatal(err)
	}
	if name != "lrm-test-demo" {
		t.Errorf("name = %q", name)
	}
	if _, err := os.Stat(filepath.Join(root, "lrm-test-demo")); err != nil {
		t.Errorf("group directory not created: %v", err)
	}
	// Controllers must have been enabled in the parent subtree.
	data, _ := os.ReadFile(filepath.Join(root, "cgroup.subtree_control"))
	if string(data) == "" {
		t.Error("subtree_control was not updated")
	}
}

func TestCreateRejectsInvalidName(t *testing.T) {
	m := New(fakeRoot(t), "lrm-test-")
	for _, bad := range []string{"", "with space", "../escape", "-leading", "way_too_long_name_that_exceeds_thirty_two_chars"} {
		if _, err := m.Create(bad); err == nil {
			t.Errorf("expected error for invalid name %q", bad)
		}
	}
}

func TestCreateRejectsDuplicate(t *testing.T) {
	m := New(fakeRoot(t), "lrm-test-")
	if _, err := m.Create("dup"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Create("dup"); err == nil {
		t.Fatal("expected duplicate-group error")
	}
}

func TestUnmanageableWhenNoControllersFile(t *testing.T) {
	m := New(t.TempDir(), "lrm-test-")
	st := m.Status()
	if st.Enabled || st.CanManage {
		t.Fatalf("empty dir should not be manageable: %+v", st)
	}
	if st.Controllers == nil {
		t.Fatal("controllers must not be nil in JSON (would serialize as null)")
	}
	if _, err := m.Create("x"); err == nil {
		t.Fatal("expected Create to fail when not manageable")
	}
}

func TestSetCPULimitValidation(t *testing.T) {
	m := New(fakeRoot(t), "lrm-test-")
	if _, err := m.Create("cpu"); err != nil {
		t.Fatal(err)
	}
	if err := m.SetCPULimit("cpu", 0); err == nil {
		t.Error("expected error for 0% limit")
	}
	if err := m.SetCPULimit("cpu", 10001); err == nil {
		t.Error("expected error for >10000% limit")
	}
}
