package cli

import (
	"context"

	"github.com/sermojohn/yamaha-np-cli/pkg/rn301"
	"github.com/spf13/cobra"
)

func (a *app) streamCmd() *cobra.Command {
	var title string
	play := a.leaf("play <URL>", "Play an internet radio stream URL",
		`Play an MP3 or WMA stream URL through the receiver's UPnP renderer
(port 8080). The command powers the receiver on if needed (6 s wait),
switches the input to SERVER (3 s wait), hands over the URL, plays it and
waits up to 15 s for the state PLAYING. Prints the stream state.

The URL must be plain http:// (the receiver cannot do HTTPS) and the format
MP3, WMA or LPCM (no AAC). Quote the URL in the shell. --title is shown on
the receiver as the song name.`,
		"  yamaha-np stream play 'http://antares.dribbcast.com/proxy/kiss961?mp=/stream' --title 'KISS FM 96.1'",
		cobra.ExactArgs(1),
		func(ctx context.Context, c *rn301.Client, argv []string) (any, error) {
			return c.PlayStream(ctx, argv[0], title)
		})
	play.Flags().StringVar(&title, "title", "Stream", "title shown on the receiver")

	stop := a.leaf("stop", "Stop the stream", "Stop the UPnP renderer.", "  yamaha-np stream stop", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return nil, c.StopStream(ctx) })

	state := a.leaf("state", "Show the stream state",
		`Show the renderer's transport state (PLAYING, STOPPED, TRANSITIONING,
NO_MEDIA_PRESENT) and the current URL and title.`,
		"  yamaha-np stream state", cobra.NoArgs,
		func(ctx context.Context, c *rn301.Client, _ []string) (any, error) { return c.StreamState(ctx) })

	return group("stream", "Play stream URLs through the UPnP renderer",
		"Play, stop and inspect internet radio URLs through the receiver's UPnP AVTransport renderer.",
		"  yamaha-np stream play 'http://host/stream.mp3' --title 'My Station'\n  yamaha-np stream state\n  yamaha-np stream stop",
		play, stop, state)
}
