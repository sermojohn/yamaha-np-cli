package rn301

import (
	"context"
	"encoding/xml"
	"strconv"
	"strings"
	"time"
)

const (
	menuPoll       = 250 * time.Millisecond
	menuReadyLimit = 15 * time.Second
	jumpResendWait = 2 * time.Second
	menuPageSize   = 8
)

// MenuLine is one visible line of a menu page.
type MenuLine struct {
	Index     int    `json:"index"` // absolute position in the whole list
	Line      int    `json:"line"`  // 1–8 on the shown page
	Text      string `json:"text"`
	Attribute string `json:"attribute"` // Container, Item or Unselectable
}

// MenuPage is one page (8 lines) of a NET RADIO or SERVER menu.
type MenuPage struct {
	Source      string     `json:"source"`
	Status      string     `json:"status"`
	Layer       int        `json:"layer"`
	Name        string     `json:"name"`
	CurrentLine int        `json:"current_line"`
	MaxLine     int        `json:"max_line"`
	Lines       []MenuLine `json:"lines"`
}

func pageStart(line int) int {
	if line < 1 {
		return 1
	}
	return ((line-1)/menuPageSize)*menuPageSize + 1
}

// MenuSource resolves the menu source: an explicit "netradio"/"server", or
// the current input when source is "" (which must be NET RADIO or SERVER).
func (c *Client) MenuSource(ctx context.Context, source string) (string, error) {
	if source != "" {
		tag, err := NormalizeSource(source)
		if err != nil {
			return "", err
		}
		if tag != "NET_RADIO" && tag != "SERVER" {
			return "", usageErr("menus exist only for netradio and server, not %s", tag)
		}
		return tag, nil
	}
	in, err := c.Input(ctx)
	if err != nil {
		return "", err
	}
	switch in {
	case "NET RADIO":
		return "NET_RADIO", nil
	case "SERVER":
		return "SERVER", nil
	}
	return "", errorf(KindUnsupported, "input is %s; menus exist only for NET RADIO and SERVER (use --source)", in)
}

type listInfoReply struct {
	Src struct {
		List struct {
			Status string `xml:"Menu_Status"`
			Layer  string `xml:"Menu_Layer"`
			Name   string `xml:"Menu_Name"`
			Lines  struct {
				Any []struct {
					XMLName xml.Name
					Txt     string `xml:"Txt"`
					Attr    string `xml:"Attribute"`
				} `xml:",any"`
			} `xml:"Current_List"`
			Current string `xml:"Cursor_Position>Current_Line"`
			Max     string `xml:"Cursor_Position>Max_Line"`
		} `xml:"List_Info"`
	} `xml:",any"`
}

// MenuList reads the menu page currently shown, waiting until the menu is
// Ready (a Busy menu shows stale lines).
func (c *Client) MenuList(ctx context.Context, source string) (*MenuPage, error) {
	tag, err := c.MenuSource(ctx, source)
	if err != nil {
		return nil, err
	}
	return c.waitReady(ctx, tag)
}

// activeMenu resolves source for a command that changes the menu: an
// explicit source must also be the current input, because the receiver
// accepts menu commands for an inactive source and ignores them.
func (c *Client) activeMenu(ctx context.Context, source string) (string, error) {
	tag, err := c.MenuSource(ctx, source)
	if err != nil || source == "" {
		return tag, err // "" already resolved from the current input
	}
	in, err := c.Input(ctx)
	if err != nil {
		return "", err
	}
	if cur, _ := SourceTag(in); cur != tag {
		return "", errorf(KindUnsupported, "input is %s, not %s; select it first (input set)", in, tag)
	}
	return tag, nil
}

// putAndWait sends a menu PUT, waits one poll so the receiver has started
// the change, then waits until the menu is Ready again.
func (c *Client) putAndWait(ctx context.Context, tag, inner string) (*MenuPage, error) {
	if _, err := c.Put(ctx, listPut(tag, inner)); err != nil {
		return nil, err
	}
	if err := c.sleep(ctx, menuPoll); err != nil {
		return nil, err
	}
	return c.waitReady(ctx, tag)
}

func (c *Client) menuList(ctx context.Context, tag string) (*MenuPage, error) {
	body, err := c.Get(ctx, "<"+tag+"><List_Info>GetParam</List_Info></"+tag+">")
	if err != nil {
		return nil, err
	}
	var r listInfoReply
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	l := r.Src.List
	atoi := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
	p := &MenuPage{
		Source:      tag,
		Status:      l.Status,
		Layer:       atoi(l.Layer),
		Name:        repairText(strings.TrimSpace(l.Name)),
		CurrentLine: atoi(l.Current),
		MaxLine:     atoi(l.Max),
		Lines:       []MenuLine{},
	}
	start := pageStart(p.CurrentLine)
	for _, ln := range l.Lines.Any {
		n := atoi(strings.TrimPrefix(ln.XMLName.Local, "Line_"))
		text := repairText(strings.TrimSpace(ln.Txt))
		if n == 0 || (text == "" && ln.Attr == "Unselectable") {
			continue
		}
		p.Lines = append(p.Lines, MenuLine{Index: start + n - 1, Line: n, Text: text, Attribute: ln.Attr})
	}
	return p, nil
}

// MenuWaitReady polls the menu until Menu_Status is Ready (up to 15 s).
// Commands sent while the menu is Busy are silently ignored by the receiver.
func (c *Client) MenuWaitReady(ctx context.Context, source string) (*MenuPage, error) {
	tag, err := c.MenuSource(ctx, source)
	if err != nil {
		return nil, err
	}
	return c.waitReady(ctx, tag)
}

func (c *Client) waitReady(ctx context.Context, tag string) (*MenuPage, error) {
	for waited := time.Duration(0); ; waited += menuPoll {
		p, err := c.menuList(ctx, tag)
		if err != nil {
			return nil, err
		}
		if c.noWait || strings.EqualFold(p.Status, "Ready") {
			return p, nil
		}
		if waited >= menuReadyLimit {
			return nil, errorf(KindTimeout, "menu still busy after %s", menuReadyLimit)
		}
		if err := c.sleep(ctx, menuPoll); err != nil {
			return nil, err
		}
	}
}

func listPut(tag, inner string) string {
	return "<" + tag + "><List_Control>" + inner + "</List_Control></" + tag + ">"
}

// MenuJump moves to absolute line n of the list (the page holding it). The
// receiver occasionally ignores a jump; it is resent once after 2 s.
func (c *Client) MenuJump(ctx context.Context, source string, n int) (*MenuPage, error) {
	tag, err := c.activeMenu(ctx, source)
	if err != nil {
		return nil, err
	}
	return c.jump(ctx, tag, n)
}

func (c *Client) jump(ctx context.Context, tag string, n int) (*MenuPage, error) {
	p, err := c.waitReady(ctx, tag)
	if err != nil {
		return nil, err
	}
	if n < 1 || n > p.MaxLine {
		return nil, usageErr("line must be 1-%d, got %d", p.MaxLine, n)
	}
	put := "<Jump_Line>" + itoa(n) + "</Jump_Line>"
	if p, err = c.putAndWait(ctx, tag, put); err != nil || c.noWait || pageStart(p.CurrentLine) == pageStart(n) {
		return p, err
	}
	if err := c.sleep(ctx, jumpResendWait); err != nil {
		return nil, err
	}
	if p, err = c.waitReady(ctx, tag); err != nil || pageStart(p.CurrentLine) == pageStart(n) {
		return p, err
	}
	if p, err = c.putAndWait(ctx, tag, put); err != nil {
		return nil, err
	}
	if pageStart(p.CurrentLine) != pageStart(n) {
		return nil, errorf(KindTimeout, "receiver ignored the jump to line %d", n)
	}
	return p, nil
}

// MenuSelect opens or plays absolute item n of the list: jump to its page,
// then select its line. [HA]
func (c *Client) MenuSelect(ctx context.Context, source string, n int) (*MenuPage, error) {
	tag, err := c.activeMenu(ctx, source)
	if err != nil {
		return nil, err
	}
	if _, err := c.jump(ctx, tag, n); err != nil {
		return nil, err
	}
	return c.directSel(ctx, tag, (n-1)%menuPageSize+1)
}

// MenuOpen opens or plays line 1–8 of the page shown. [HA]
func (c *Client) MenuOpen(ctx context.Context, source string, line int) (*MenuPage, error) {
	if line < 1 || line > menuPageSize {
		return nil, usageErr("line must be 1-8, got %d", line)
	}
	tag, err := c.activeMenu(ctx, source)
	if err != nil {
		return nil, err
	}
	if _, err := c.waitReady(ctx, tag); err != nil {
		return nil, err
	}
	return c.directSel(ctx, tag, line)
}

func (c *Client) directSel(ctx context.Context, tag string, line int) (*MenuPage, error) {
	return c.putAndWait(ctx, tag, "<Direct_Sel>Line_"+itoa(line)+"</Direct_Sel>")
}

// MenuBack goes up one menu level. [HA]
func (c *Client) MenuBack(ctx context.Context, source string) (*MenuPage, error) {
	tag, err := c.activeMenu(ctx, source)
	if err != nil {
		return nil, err
	}
	if _, err := c.waitReady(ctx, tag); err != nil {
		return nil, err
	}
	return c.putAndWait(ctx, tag, "<Cursor>Return</Cursor>")
}
