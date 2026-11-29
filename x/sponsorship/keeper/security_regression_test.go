package keeper_test

import (
	"errors"
	"math"
	"testing"

	"github.com/zerone-chain/zerone/x/sponsorship/keeper"
	"github.com/zerone-chain/zerone/x/sponsorship/types"
)

func TestCreateBountyOrder_RejectsEndBlockOverflow(t *testing.T) {
	k, ctx, bk, _ := setup(t)
	srv := keeper.NewMsgServerImpl(k)

	sponsor := mkAddr("sponsor_overflow____")
	bk.setBalance(sponsor.String(), "uzrn", 1_000_000)

	currentBlock := uint64(ctx.BlockHeight()) // 1000

	for _, duration := range []uint64{
		math.MaxUint64,
		math.MaxUint64 - currentBlock + 1,
	} {
		_, err := srv.CreateBountyOrder(ctx, &types.MsgCreateBountyOrder{
			Sponsor:          sponsor.String(),
			Domain:           "physics",
			PricePerArtifact: "1000",
			TargetCount:      1,
			DurationBlocks:   duration,
		})
		if !errors.Is(err, types.ErrInvalidConfig) {
			t.Fatalf("duration=%d: expected ErrInvalidConfig on EndBlock overflow, got %v", duration, err)
		}
		// Escrow must not have been deducted on rejected message.
		if got := bk.balances[sponsor.String()]["uzrn"]; got != 1_000_000 {
			t.Fatalf("duration=%d: sponsor balance changed to %d on rejected bounty", duration, got)
		}
	}

	// Exact non-overflowing boundary (currentBlock + duration == MaxUint64) succeeds with EndBlock > StartBlock.
	maxSafeDuration := math.MaxUint64 - currentBlock
	resp, err := srv.CreateBountyOrder(ctx, &types.MsgCreateBountyOrder{
		Sponsor:          sponsor.String(),
		Domain:           "physics",
		PricePerArtifact: "1000",
		TargetCount:      1,
		DurationBlocks:   maxSafeDuration,
	})
	if err != nil {
		t.Fatalf("max safe duration rejected unexpectedly: %v", err)
	}
	order, found := k.GetBountyOrder(ctx, resp.BountyId)
	if !found {
		t.Fatal("order not stored")
	}
	if order.EndBlock != math.MaxUint64 || order.EndBlock <= order.StartBlock {
		t.Fatalf("unexpected bounds: start=%d end=%d", order.StartBlock, order.EndBlock)
	}
}
