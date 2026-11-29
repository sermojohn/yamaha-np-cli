package rn301

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const netListGet = "<NET_RADIO><List_Info>GetParam"

func page1of12(t *testing.T) string {
	return strings.Replace(fixture(t, "netradio_list_page2.xml"), "<Current_Line>9</Current_Line>", "<Current_Line>1</Current_Line>", 1)
}

func TestMenuList(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_info.xml"))
	p, err := f.client().MenuList(context.Background(), "netradio")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	want := `{"source":"NET_RADIO","status":"Ready","layer":1,"name":"","current_line":1,"max_line":0,"lines":[]}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMenuListPage2(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_page2.xml"))
	p, err := f.client().MenuList(context.Background(), "netradio")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Lines) != 4 {
		t.Fatalf("lines %+v", p.Lines)
	}
	if want := (MenuLine{Index: 9, Line: 1, Text: "Jazz", Attribute: "Container"}); p.Lines[0] != want {
		t.Errorf("line0 %+v", p.Lines[0])
	}
	if p.Lines[1].Text != "Raadio Päev" || p.Lines[2].Text != "Rock & Roll FM" || p.Lines[3].Index != 12 {
		t.Errorf("lines %+v", p.Lines)
	}
}

func TestMenuWaitReady(t *testing.T) {
	f := newFake(t)
	busy, ready := fixture(t, "netradio_list_busy.xml"), fixture(t, "netradio_list_info.xml")
	f.seq(netListGet, ok(busy), ok(busy), ok(ready))
	p, err := f.client().MenuWaitReady(context.Background(), "NET_RADIO")
	if err != nil || p.Status != "Ready" {
		t.Fatalf("%+v %v", p, err)
	}
	if n := len(f.sleeps()); n != 2 {
		t.Errorf("sleeps %d, want 2", n)
	}
}

func TestMenuWaitReadyTimeout(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_busy.xml"))
	_, err := f.client().MenuWaitReady(context.Background(), "NET_RADIO")
	mustKind(t, err, KindTimeout)
	if got := f.totalSlept(); got != 15*time.Second {
		t.Errorf("slept %v", got)
	}
}

func TestMenuSelect(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_page2.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	c := f.client()
	if _, err := c.MenuSelect(context.Background(), "netradio", 11); err != nil {
		t.Fatal(err)
	}
	puts := f.bodies(`cmd="PUT"`)
	if len(puts) != 2 ||
		!strings.Contains(puts[0], "<NET_RADIO><List_Control><Jump_Line>11</Jump_Line></List_Control></NET_RADIO>") ||
		!strings.Contains(puts[1], "<NET_RADIO><List_Control><Direct_Sel>Line_3</Direct_Sel></List_Control></NET_RADIO>") {
		t.Errorf("PUTs %v", puts)
	}
	for _, n := range []int{13, 0} {
		_, err := c.MenuSelect(context.Background(), "netradio", n)
		mustKind(t, err, KindUsage)
	}
	if len(f.bodies(`cmd="PUT"`)) != 2 {
		t.Error("out-of-range select was sent")
	}
}

func TestMenuJumpResend(t *testing.T) {
	f := newFake(t)
	p1, p2 := page1of12(t), fixture(t, "netradio_list_page2.xml")
	f.seq(netListGet, ok(p1), ok(p1), ok(p1), ok(p2))
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	p, err := f.client().MenuJump(context.Background(), "netradio", 10)
	if err != nil {
		t.Fatal(err)
	}
	if p.CurrentLine != 9 {
		t.Errorf("current line %d", p.CurrentLine)
	}
	if n := len(f.bodies("<Jump_Line>10</Jump_Line>")); n != 2 {
		t.Errorf("Jump_Line sent %d times, want 2", n)
	}
}

func TestMenuOpenBack(t *testing.T) {
	f := newFake(t)
	f.on(netListGet, 200, fixture(t, "netradio_list_page2.xml"))
	f.on(`cmd="PUT"`, 200, putOK)
	f.on("<Input_Sel>GetParam", 200, inputReply("NET RADIO"))
	c := f.client()
	if _, err := c.MenuOpen(context.Background(), "netradio", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := c.MenuBack(context.Background(), "netradio"); err != nil {
		t.Fatal(err)
	}
	if len(f.bodies("<NET_RADIO><List_Control><Direct_Sel>Line_2</Direct_Sel></List_Control></NET_RADIO>")) != 1 {
		t.Error("no open")
	}
	if len(f.bodies("<NET_RADIO><List_Control><Cursor>Return</Cursor></List_Control></NET_RADIO>")) != 1 {
		t.Error("no back")
	}
	for _, l := range []int{0, 9} {
		_, err := c.MenuOpen(context.Background(), "netradio", l)
		mustKind(t, err, KindUsage)
	}
}

func TestMenuSourceDefault(t *testing.T) {
	f := newFake(t)
	f.seq("<Input_Sel>GetParam", ok(inputReply("Spotify")), ok(inputReply("SERVER")))
	c := f.client()
	_, err := c.MenuSource(context.Background(), "")
	mustKind(t, err, KindUnsupported)
	if s, err := c.MenuSource(context.Background(), ""); err != nil || s != "SERVER" {
		t.Errorf("%q %v", s, err)
	}
	_, err = c.MenuSource(context.Background(), "spotify")
	mustKind(t, err, KindUsage)
}
