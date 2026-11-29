package rn301

import (
	"context"
	"reflect"
	"testing"
)

func TestSystemInfo(t *testing.T) {
	f := newFake(t)
	f.on("<System><Config>GetParam", 200, fixture(t, "system_config.xml"))
	si, err := f.client().SystemInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := SystemInfo{Model: "R-N301", SystemID: "0E68C693", Version: "1.13/0.05", Features: map[string]bool{
		"Main_Zone": true, "Tuner": true, "Spotify": true, "Pandora": false, "SERVER": true, "NET_RADIO": true, "AirPlay": true}}
	if !reflect.DeepEqual(*si, want) {
		t.Errorf("got %+v", *si)
	}
}

func TestNetworkStandby(t *testing.T) {
	f := newFake(t)
	f.on("Network_Standby", 200, fixture(t, "network_standby.xml"))
	on, err := f.client().NetworkStandby(context.Background())
	if err != nil || !on {
		t.Errorf("%v %v", on, err)
	}
	if len(f.bodies("<System><Misc><Network><Network_Standby>GetParam</Network_Standby></Network></Misc></System>")) != 1 {
		t.Error("wrong request")
	}
}

func TestRaw(t *testing.T) {
	f := newFake(t)
	vol := fixture(t, "volume.xml")
	f.on("<Lvl>GetParam", 200, vol)
	f.on("<Lvl><Val>500", 200, ync("3", ""))
	c := f.client()
	r, err := c.Raw(context.Background(), "get", volumeFrag)
	if err != nil || r.RC != 0 || r.Body != vol {
		t.Errorf("%+v %v", r, err)
	}
	r, err = c.Raw(context.Background(), "PUT", "<Main_Zone><Volume><Lvl><Val>500</Val><Exp>0</Exp><Unit></Unit></Lvl></Volume></Main_Zone>")
	if err != nil || r.RC != 3 {
		t.Errorf("%+v %v", r, err)
	}
	if n := len(f.bodies(`cmd="PUT"`)); n != 1 {
		t.Errorf("PUT sent %d times", n)
	}
	_, err = c.Raw(context.Background(), "POST", volumeFrag)
	mustKind(t, err, KindUsage)
}
