package keeper_test

import (
	"math"
	"math/big"
	"testing"

	"github.com/zerone-chain/zerone/x/ibcratelimit/types"
)

func TestSecurity_WindowOverflowDoesNotResetRateLimit(t *testing.T) {
	k, ctx := setupKeeperAtHeight(t, 500)
	k.SetRateLimit(ctx, &types.RateLimit{
		ChannelId:    "channel-0",
		Denom:        "uzrn",
		MaxSend:      "1000",
		MaxRecv:      "1000",
		WindowBlocks: math.MaxUint64 - 100,
		CurrentSend:  "900",
		CurrentRecv:  "0",
		WindowStart:  500,
	})

	// Previously WindowStart + WindowBlocks wrapped < 500 and reset CurrentSend to 0
	if err := k.CheckAndUpdateSendQuota(ctx, "channel-0", "uzrn", big.NewInt(900)); err == nil {
		t.Fatal("expected send quota exceeded (overflow must not reset window)")
	}
}

func TestSecurity_RejectNegativeQuotaAmounts(t *testing.T) {
	k, ctx := setupKeeperAtHeight(t, 500)
	k.SetRateLimit(ctx, &types.RateLimit{
		ChannelId:    "channel-1",
		Denom:        "uzrn",
		MaxSend:      "1000",
		MaxRecv:      "1000",
		WindowBlocks: 100,
		CurrentSend:  "900",
		CurrentRecv:  "900",
		WindowStart:  500,
	})

	if err := k.CheckAndUpdateSendQuota(ctx, "channel-1", "uzrn", big.NewInt(-500)); err == nil {
		t.Fatal("expected negative send quota amount to be rejected")
	}
	if err := k.CheckAndUpdateRecvQuota(ctx, "channel-1", "uzrn", big.NewInt(-500)); err == nil {
		t.Fatal("expected negative recv quota amount to be rejected")
	}
	rl, _ := k.GetRateLimit(ctx, "channel-1", "uzrn")
	if rl.CurrentSend != "900" || rl.CurrentRecv != "900" {
		t.Fatalf("quota counters mutated on negative input: send=%s recv=%s", rl.CurrentSend, rl.CurrentRecv)
	}
}
