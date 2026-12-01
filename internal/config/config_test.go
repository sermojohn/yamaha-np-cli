package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadMissingIsEmpty(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || c.Host != "" || len(c.Stations) != 0 || c.Stations == nil || c.LocalStore == nil {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c := &Config{Host: "192.168.1.15"}
	c.SetStation("Zeppelin", "http://radiostreaming.ert.gr/ert-zeppelin")
	c.SetStation("kiss", "http://a/kiss")
	c.SetLocal("ERA Sport", 101.8)
	if err := c.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("got %+v %v", got, err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestStations(t *testing.T) {
	c := &Config{}
	if c.SetStation("Kiss", "http://a") {
		t.Error("new station reported as replaced")
	}
	if !c.SetStation("kiss", "http://b") || len(c.Stations) != 1 || c.Stations[0].URL != "http://b" {
		t.Errorf("replace: %+v", c.Stations)
	}
	c.SetStation("Zeppelin", "http://z")
	if !reflect.DeepEqual(c.Names(), []string{"kiss", "Zeppelin"}) {
		t.Errorf("names %v", c.Names())
	}
	if !c.RemoveStation("KISS") || c.RemoveStation("kiss") || c.Find("zeppelin") != 0 {
		t.Errorf("remove: %+v", c.Stations)
	}
}

func TestLocalStore(t *testing.T) {
	c := &Config{}
	if c.SetLocal("Sport", 101.8) {
		t.Error("new entry reported as replaced")
	}
	if !c.SetLocal("sport", 102.1) || len(c.LocalStore) != 1 || c.LocalStore[0].Freq != 102.1 {
		t.Errorf("replace: %+v", c.LocalStore)
	}
	c.SetLocal("Melodia", 99.2)
	if !reflect.DeepEqual(c.LocalNames(), []string{"sport", "Melodia"}) {
		t.Errorf("names %v", c.LocalNames())
	}
	if !c.RemoveLocal("SPORT") || c.RemoveLocal("sport") || c.FindLocal("melodia") != 0 {
		t.Errorf("remove: %+v", c.LocalStore)
	}
}

// An older config file without "localstore" still loads.
func TestLoadWithoutLocalStore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte(`{"host":"h","stations":[]}`), 0o644)
	c, err := Load(p)
	if err != nil || c.LocalStore == nil {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestLoadInvalid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte("{"), 0o644)
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "not valid JSON") {
		t.Errorf("err %v", err)
	}
}

func TestPathEnv(t *testing.T) {
	p, err := Path(func(k string) string {
		if k == EnvPath {
			return "/x/c.json"
		}
		return ""
	})
	if err != nil || p != "/x/c.json" {
		t.Errorf("%q %v", p, err)
	}
}
