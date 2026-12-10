package focuschat

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestDeviceChatsFrom(t *testing.T) {
	live := map[string]bool{"s1": true, "s2": true}
	exists := func(id string) bool { return live[id] }
	for _, tc := range []struct {
		name    string
		devices map[string]string
		have    []Chat
		want    []Chat
	}{
		{name: "none", devices: nil, want: nil},
		{
			name:    "some",
			devices: map[string]string{"d2": "s2", "d1": "s1"},
			want: []Chat{
				{SessionID: "s1", CreatedBy: CreatedByPhone, DeviceID: "d1", Tasks: []Task{}},
				{SessionID: "s2", CreatedBy: CreatedByPhone, DeviceID: "d2", Tasks: []Task{}},
			},
		},
		{name: "deleted session", devices: map[string]string{"d1": "gone"}, want: nil},
		{name: "blank entries", devices: map[string]string{"": "s1", "d2": " "}, want: nil},
		{
			name:    "already a focus chat",
			devices: map[string]string{"d1": "s1", "d2": "s2"},
			have:    []Chat{{SessionID: "s1", CreatedBy: CreatedByPhone, DeviceID: "d1"}},
			want:    []Chat{{SessionID: "s2", CreatedBy: CreatedByPhone, DeviceID: "d2", Tasks: []Task{}}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := DeviceChatsFrom(tc.devices, exists, tc.have)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMigrateDeviceChatsRunsOnce(t *testing.T) {
	s := New(t.TempDir())
	devices := map[string]string{"d1": "s1", "d2": "gone"}
	exists := func(id string) bool { return id == "s1" }
	read := func() (map[string]string, error) { return devices, nil }

	n, err := s.MigrateDeviceChats(read, exists)
	if err != nil || n != 1 {
		t.Fatalf("first run: %d, %v", n, err)
	}
	c, ok, err := s.Get("s1")
	if err != nil || !ok || c.CreatedBy != CreatedByPhone || c.DeviceID != "d1" {
		t.Fatalf("moved chat: %+v %v %v", c, ok, err)
	}
	// A device chat made after the move is not picked up by a second run:
	// the mark says it is done (the remote chat handler records new ones).
	devices["d3"] = "s1b"
	n, err = s.MigrateDeviceChats(read, func(string) bool { return true })
	if err != nil || n != 0 {
		t.Fatalf("second run: %d, %v", n, err)
	}
	all, _ := s.List()
	if len(all) != 1 {
		t.Fatalf("chats after two runs: %+v", all)
	}
}

func TestMigrateDeviceChatsWithNothingStillMarks(t *testing.T) {
	s := New(t.TempDir())
	n, err := s.MigrateDeviceChats(func() (map[string]string, error) { return nil, nil }, func(string) bool { return true })
	if err != nil || n != 0 {
		t.Fatalf("empty run: %d, %v", n, err)
	}
	if _, err := os.Stat(s.migratedMark()); err != nil {
		t.Fatalf("mark: %v", err)
	}
}

func TestMigrateDeviceChatsReadErrorLeavesNoMark(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.MigrateDeviceChats(func() (map[string]string, error) { return nil, errors.New("broken") }, func(string) bool { return true }); err == nil {
		t.Fatal("want an error")
	}
	if _, err := os.Stat(s.migratedMark()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("mark written after a failed read: %v", err)
	}
}
