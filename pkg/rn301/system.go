package rn301

import (
	"context"
	"encoding/xml"
	"strings"
)

// SystemInfo identifies the receiver.
type SystemInfo struct {
	Model    string          `json:"model"`
	SystemID string          `json:"system_id"`
	Version  string          `json:"version"`
	Features map[string]bool `json:"features"`
}

// SystemInfo reads model, serial (System_ID), firmware and which sources exist. [HA]
func (c *Client) SystemInfo(ctx context.Context) (*SystemInfo, error) {
	body, err := c.Get(ctx, "<System><Config>GetParam</Config></System>")
	if err != nil {
		return nil, err
	}
	var r struct {
		Cfg struct {
			Model    string `xml:"Model_Name"`
			ID       string `xml:"System_ID"`
			Version  string `xml:"Version"`
			Features struct {
				Any []struct {
					XMLName xml.Name
					Value   string `xml:",chardata"`
				} `xml:",any"`
			} `xml:"Feature_Existence"`
		} `xml:"System>Config"`
	}
	if err := unmarshal(body, &r); err != nil {
		return nil, err
	}
	si := &SystemInfo{Model: r.Cfg.Model, SystemID: r.Cfg.ID, Version: r.Cfg.Version, Features: map[string]bool{}}
	for _, f := range r.Cfg.Features.Any {
		si.Features[f.XMLName.Local] = strings.TrimSpace(f.Value) == "1"
	}
	return si, nil
}

// NetworkStandby reports whether Network Standby is on (needed for power-on
// over the network).
func (c *Client) NetworkStandby(ctx context.Context) (bool, error) {
	body, err := c.Get(ctx, "<System><Misc><Network><Network_Standby>GetParam</Network_Standby></Network></Misc></System>")
	if err != nil {
		return false, err
	}
	var r struct {
		V string `xml:"System>Misc>Network>Network_Standby"`
	}
	if err := unmarshal(body, &r); err != nil {
		return false, err
	}
	return onOff(r.V), nil
}

// RawResult is the receiver's reply to a raw command.
type RawResult struct {
	RC   int    `json:"rc"`
	Body string `json:"body"`
}

// Raw sends fragment inside <YAMAHA_AV cmd="GET|PUT"> as-is. A non-zero RC
// is reported in the result, not as an error; there is no RC 4 retry.
func (c *Client) Raw(ctx context.Context, cmd, fragment string) (*RawResult, error) {
	cmd = strings.ToUpper(strings.TrimSpace(cmd))
	if cmd != "GET" && cmd != "PUT" {
		return nil, usageErr("raw command must be get or put, got %q", cmd)
	}
	rc, body, err := c.do(ctx, cmd, fragment)
	if err != nil {
		return nil, err
	}
	return &RawResult{RC: rc, Body: string(body)}, nil
}
