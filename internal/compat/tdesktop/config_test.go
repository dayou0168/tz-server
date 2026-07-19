package tdesktop

import (
	"testing"
	"time"

	"github.com/iamxvbaba/td/tg"
)

func TestBuildConfigIncludesDefaultReaction(t *testing.T) {
	config := BuildConfig(2, "127.0.0.1", 2398, time.Unix(1, 0), "https://telesrv.net")
	reaction, ok := config.GetReactionsDefault()
	if !ok {
		t.Fatal("reactions_default is absent")
	}
	emoji, ok := reaction.(*tg.ReactionEmoji)
	if !ok || emoji.Emoticon != DefaultReactionEmoticon {
		t.Fatalf("reactions_default = %#v, want %q emoji", reaction, DefaultReactionEmoticon)
	}
}

func TestBuildConfigAdvertisesOnlyInternalDC(t *testing.T) {
	config := BuildConfig(2, "192.0.2.10", 2398, time.Unix(1, 0), "https://telesrv.net")
	if len(config.DCOptions) != 1 {
		t.Fatalf("len(DCOptions) = %d, want 1", len(config.DCOptions))
	}
	option := config.DCOptions[0]
	if option.ID != 2 || option.IPAddress != "192.0.2.10" || option.Port != 2398 {
		t.Fatalf("DCOptions[0] = %+v, want DC2 192.0.2.10:2398", option)
	}
	if !option.Static || !option.ThisPortOnly {
		t.Fatalf("DCOptions[0] flags = static:%v this_port_only:%v, want both true", option.Static, option.ThisPortOnly)
	}
	if option.Ipv6 || option.MediaOnly || option.TCPObfuscatedOnly || option.CDN || len(option.Secret) != 0 {
		t.Fatalf("DCOptions[0] has unexpected alternate-route flags: %+v", option)
	}
}
