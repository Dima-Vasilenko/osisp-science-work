package disk

import (
	"os"
	"path/filepath"
	"testing"
)

func TestIsPartitionOf(t *testing.T) {
	all := map[string]counters{
		"nvme0n1":   {},
		"nvme0n1p1": {},
		"nvme0n1p2": {},
		"sda":       {},
		"sda1":      {},
		"vda":       {},
		"vda15":     {},
	}
	cases := map[string]bool{
		"nvme0n1p1": true,
		"nvme0n1p2": true,
		"sda1":      true,
		"vda15":     true,
		"nvme0n1":   false,
		"sda":       false,
		"vda":       false,
	}
	for name, want := range cases {
		if got := isPartitionOf(name, all); got != want {
			t.Errorf("isPartitionOf(%q) = %v, want %v", name, got, want)
		}
	}

	// A partition-looking name with no whole disk present must not be dropped.
	only := map[string]counters{"sdb1": {}}
	if isPartitionOf("sdb1", only) {
		t.Error("sdb1 should not be treated as a partition when sdb is absent")
	}
}

func TestSkipDevice(t *testing.T) {
	for _, name := range []string{"loop0", "ram1", "fd0", "sr0"} {
		if !skipDevice(name) {
			t.Errorf("expected %q to be skipped", name)
		}
	}
	for _, name := range []string{"sda", "nvme0n1", "vda"} {
		if skipDevice(name) {
			t.Errorf("expected %q to be kept", name)
		}
	}
}

func TestReadDiskstatsDropsPartitions(t *testing.T) {
	dir := t.TempDir()
	content := `   8       0 sda 100 0 2000 0 50 0 1500 0 0 0 0
   8       1 sda1 100 0 1000 0 50 0 750 0 0 0 0
 259       0 nvme0n1 200 0 4000 0 60 0 3000 0 0 0 0
 259       1 nvme0n1p1 200 0 4000 0 60 0 3000 0 0 0 0
   7       0 loop0 10 0 10 0 10 0 10 0 0 0 0
`
	if err := os.WriteFile(filepath.Join(dir, "diskstats"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &Collector{procRoot: dir}
	got, err := c.readDiskstats()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["sda1"]; ok {
		t.Error("partition sda1 should be dropped")
	}
	if _, ok := got["nvme0n1p1"]; ok {
		t.Error("partition nvme0n1p1 should be dropped")
	}
	if _, ok := got["loop0"]; ok {
		t.Error("loop device should be skipped")
	}
	sda, ok := got["sda"]
	if !ok {
		t.Fatal("whole disk sda missing")
	}
	if sda.sectorsRead != 2000 || sda.sectorsWrite != 1500 {
		t.Errorf("unexpected sda counters: %+v", sda)
	}
	if len(got) != 2 {
		t.Errorf("expected sda and nvme0n1 only, got %d devices: %v", len(got), got)
	}
}

func TestUnescape(t *testing.T) {
	if got := unescape(`/mnt/with\040space`); got != "/mnt/with space" {
		t.Errorf("unescape = %q", got)
	}
}
