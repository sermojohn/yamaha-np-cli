package rn301

import (
	"context"
	"net/http"
	"strings"
	"time"
)

const (
	avtService    = "urn:schemas-upnp-org:service:AVTransport:1"
	playPoll      = 1 * time.Second
	playPollTries = 15
)

// avt calls one UPnP AVTransport action. argsXML follows <InstanceID>0</InstanceID>.
func (c *Client) avt(ctx context.Context, action, argsXML string) ([]byte, error) {
	payload := `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:` +
		action + ` xmlns:u="` + avtService + `"><InstanceID>0</InstanceID>` + argsXML + `</u:` + action + `></s:Body></s:Envelope>`
	body, status, err := c.post(ctx, c.avtURL, payload, map[string]string{"SOAPACTION": `"` + avtService + "#" + action + `"`})
	if err != nil {
		return nil, err
	}
	if status == http.StatusOK {
		return body, nil
	}
	var fault struct {
		Code int    `xml:"Body>Fault>detail>UPnPError>errorCode"`
		Desc string `xml:"Body>Fault>detail>UPnPError>errorDescription"`
	}
	if unmarshal(body, &fault) == nil && fault.Code != 0 {
		return nil, &Error{Kind: KindUPnP, UPnPCode: fault.Code, Msg: "UPnP error " + itoa(fault.Code) + ": " + fault.Desc}
	}
	return nil, errorf(KindProtocol, "stream renderer answered HTTP %d", status)
}

// StreamState is the UPnP renderer's transport state and current media.
type StreamState struct {
	State  string `json:"state"` // PLAYING, STOPPED, TRANSITIONING, NO_MEDIA_PRESENT, …
	Status string `json:"status"`
	URI    string `json:"uri,omitempty"`
	Title  string `json:"title,omitempty"`
}

func (c *Client) transportInfo(ctx context.Context) (state, status string, err error) {
	body, err := c.avt(ctx, "GetTransportInfo", "")
	if err != nil {
		return "", "", err
	}
	var r struct {
		State  string `xml:"Body>GetTransportInfoResponse>CurrentTransportState"`
		Status string `xml:"Body>GetTransportInfoResponse>CurrentTransportStatus"`
	}
	if err := unmarshal(body, &r); err != nil {
		return "", "", err
	}
	return r.State, r.Status, nil
}

func (c *Client) mediaInfo(ctx context.Context) (uri, title string, err error) {
	body, err := c.avt(ctx, "GetMediaInfo", "")
	if err != nil {
		return "", "", err
	}
	var r struct {
		URI  string `xml:"Body>GetMediaInfoResponse>CurrentURI"`
		Meta string `xml:"Body>GetMediaInfoResponse>CurrentURIMetaData"`
	}
	if err := unmarshal(body, &r); err != nil {
		return "", "", err
	}
	var didl struct {
		Title string `xml:"item>title"`
	}
	if strings.TrimSpace(r.Meta) != "" {
		_ = unmarshal([]byte(r.Meta), &didl) // metadata is optional; ignore if unreadable
	}
	return r.URI, didl.Title, nil
}

// StreamState reads the renderer's state and what it is playing.
func (c *Client) StreamState(ctx context.Context) (*StreamState, error) {
	state, status, err := c.transportInfo(ctx)
	if err != nil {
		return nil, err
	}
	return c.withMedia(ctx, state, status)
}

func (c *Client) withMedia(ctx context.Context, state, status string) (*StreamState, error) {
	uri, title, err := c.mediaInfo(ctx)
	if err != nil {
		return nil, err
	}
	return &StreamState{State: state, Status: status, URI: uri, Title: title}, nil
}

// CheckStreamURL returns a usage error unless url is one the receiver can
// play: plain http:// (it cannot do HTTPS).
func CheckStreamURL(url string) error {
	if strings.HasPrefix(strings.ToLower(url), "https://") {
		return usageErr("the receiver cannot play https streams (UPnP 600); use the http:// URL")
	}
	if !strings.HasPrefix(strings.ToLower(url), "http://") {
		return usageErr("stream URL must start with http://, got %q", url)
	}
	return nil
}

// PlayStream plays an internet radio URL (MP3/WMA over plain http) through
// the receiver's UPnP renderer: power on if needed, switch input to SERVER,
// hand over the URL with DIDL-Lite metadata, play, and wait up to 15 s for
// PLAYING. The title shows on the receiver as the song name (default "Stream").
func (c *Client) PlayStream(ctx context.Context, url, title string) (*StreamState, error) {
	if err := CheckStreamURL(url); err != nil {
		return nil, err
	}
	if title == "" {
		title = "Stream"
	}
	if err := c.PowerOn(ctx); err != nil {
		return nil, err
	}
	if err := c.SetInput(ctx, "SERVER"); err != nil {
		return nil, err
	}
	didl := `<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">` +
		`<item id="1" parentID="0" restricted="1"><dc:title>` + escape(title) + `</dc:title>` +
		`<upnp:class>object.item.audioItem.musicTrack</upnp:class>` +
		`<res protocolInfo="http-get:*:audio/mpeg:DLNA.ORG_PN=MP3">` + escape(url) + `</res></item></DIDL-Lite>`
	if _, err := c.avt(ctx, "SetAVTransportURI", "<CurrentURI>"+escape(url)+"</CurrentURI><CurrentURIMetaData>"+escape(didl)+"</CurrentURIMetaData>"); err != nil {
		return nil, err
	}
	if _, err := c.avt(ctx, "Play", "<Speed>1</Speed>"); err != nil {
		return nil, err
	}
	if c.noWait {
		return c.StreamState(ctx)
	}
	var state, status string
	for i := 0; i < playPollTries; i++ {
		if err := c.sleep(ctx, playPoll); err != nil {
			return nil, err
		}
		var err error
		if state, status, err = c.transportInfo(ctx); err != nil {
			return nil, err
		}
		if state == "PLAYING" {
			return c.withMedia(ctx, state, status)
		}
	}
	return nil, errorf(KindTimeout, "stream not playing after %d s (state: %s)", playPollTries, state)
}

// StopStream stops the renderer.
func (c *Client) StopStream(ctx context.Context) error {
	_, err := c.avt(ctx, "Stop", "")
	return err
}
