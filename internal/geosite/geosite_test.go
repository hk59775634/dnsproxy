package geosite

import (
	"os"
	"testing"
)

func TestLoadListCN(t *testing.T) {
	path := os.Getenv("DLC_DAT")
	if path == "" {
		path = "../../data/dlc.dat"
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("no dlc.dat", path)
	}
	m, err := LoadList(path, "cn")
	if err != nil {
		t.Fatal(err)
	}
	if !m.Match("www.baidu.com") {
		t.Fatal("expected www.baidu.com in cn geosite")
	}
}
