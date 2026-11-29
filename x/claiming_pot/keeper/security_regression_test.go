package keeper_test

import (
	"math"
	"testing"

	"github.com/zerone-chain/zerone/x/claiming_pot/keeper"
	"github.com/zerone-chain/zerone/x/claiming_pot/types"
)

func TestSecurity_RegistrationAgeNoUint64Underflow(t *testing.T) {
	msgSrv, k, ctx, _, ak, _ := setupMsgServer(t)
	claimant := testAddr("sec-claimant")
	// regBlock > currentBlock (100) previously underflowed uint64 to ~2^64 >= 1000
	ak.registrationBlocks[claimant] = 200

	potResp, err := msgSrv.CreatePot(ctx, &types.MsgCreatePot{
		Authority:   k.GetAuthority(),
		Name:        "aged-sec-pot",
		TotalAmount: "5000000",
		Schedule: &types.VestingSchedule{
			StartBlock:  50,
			CliffBlocks: 10,
			EndBlock:    100,
		},
		Eligibility: &types.EligibilityCriteria{
			MinRegistrationAge: 1000,
		},
	})
	if err != nil {
		t.Fatalf("CreatePot failed: %v", err)
	}

	if _, err := msgSrv.Claim(ctx, &types.MsgClaim{
		Claimant: claimant,
		PotId:    potResp.PotId,
	}); err == nil {
		t.Fatal("expected Claim to fail when regBlock > currentBlock (no uint64 underflow bypass)")
	}
}

func TestSecurity_CalculateClaimableNoCliffOverflow(t *testing.T) {
	pot := &types.ClaimingPot{
		TotalAmount:   "1000000",
		ClaimedAmount: "0",
		Schedule: &types.VestingSchedule{
			StartBlock:  math.MaxUint64 - 5,
			CliffBlocks: 10,
			EndBlock:    math.MaxUint64,
		},
	}
	got := keeper.CalculateClaimable(pot, math.MaxUint64-4)
	if got.Sign() != 0 {
		t.Fatalf("expected 0 claimable before overflowing cliff, got %s", got.String())
	}
}
