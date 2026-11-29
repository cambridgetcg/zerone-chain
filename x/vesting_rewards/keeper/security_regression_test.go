package keeper_test

import (
	"errors"
	"math/big"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"

	commontypes "github.com/zerone-chain/zerone/x/common/types"
	"github.com/zerone-chain/zerone/x/vesting_rewards/types"
)

func TestFalsifyVesting_RejectsNonAuthority(t *testing.T) {
	ms, k, ctx := setupMsgServer(t)

	alice := sdk.AccAddress("alice_honest________").String()
	attacker := sdk.AccAddress("random_unprivileged_").String()

	created, err := ms.CreateVesting(ctx, &types.MsgCreateVesting{
		Authority:    "authority",
		Beneficiary:  alice,
		Amount:       "1000000",
		Category:     types.VestingCategory_VESTING_CATEGORY_VERIFICATION_REWARD,
		LinkedFactId: "fact-honest-1",
	})
	if err != nil {
		t.Fatalf("CreateVesting failed: %v", err)
	}

	// Arbitrary unprivileged account must be rejected.
	_, err = ms.FalsifyVesting(ctx, &types.MsgFalsifyVesting{
		Challenger: attacker,
		VestingId:  created.VestingId,
		Reason:     "unauthorized falsification attempt",
	})
	if !errors.Is(err, types.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for non-authority challenger, got: %v", err)
	}

	// Schedule must remain active.
	sched, found := k.GetVestingSchedule(ctx, created.VestingId)
	if !found {
		t.Fatal("schedule missing")
	}
	if sched.Status != string(types.VestingStatusActive) {
		t.Fatalf("expected schedule to remain active, got %q", sched.Status)
	}

	// Module authority may still trigger falsification clawback.
	resp, err := ms.FalsifyVesting(ctx, &types.MsgFalsifyVesting{
		Challenger: "authority",
		VestingId:  created.VestingId,
		Reason:     "adjudicated falsification",
	})
	if err != nil {
		t.Fatalf("authority FalsifyVesting failed: %v", err)
	}
	if !resp.VestingPaused {
		t.Fatalf("expected VestingPaused=true")
	}
	schedAfter, _ := k.GetVestingSchedule(ctx, created.VestingId)
	if schedAfter.Status != string(types.VestingStatusFalsified) {
		t.Fatalf("expected falsified status after authority call, got %q", schedAfter.Status)
	}
}

func TestValidateRevenueSplit_RejectsUint64Wraparound(t *testing.T) {
	q := uint64(1) << 62
	wrapSplit := &commontypes.RevenueSplit{
		ContributorBps: q,
		ProtocolBps:    q,
		ResearchBps:    q,
		DevelopmentBps: q + 1_000_000,
	}
	if err := types.ValidateRevenueSplit(wrapSplit); err == nil {
		t.Fatal("expected ValidateRevenueSplit to reject uint64-wrapping BPS values")
	}

	half := uint64(1) << 63
	wrapSub := &commontypes.ProtocolSubSplit{
		CitationBps:     half,
		VerificationBps: half,
		TreasuryBps:     1_000_000,
	}
	if err := types.ValidateProtocolSubSplit(wrapSub); err == nil {
		t.Fatal("expected ValidateProtocolSubSplit to reject uint64-wrapping BPS values")
	}
}

func TestUpdateParams_EnforcesValidateParams(t *testing.T) {
	ms, k, ctx := setupMsgServer(t)

	// 1. Non-wrapping invalid sum must be rejected by UpdateParams.
	badParams := types.DefaultParams()
	badParams.RevenueSplit = &commontypes.RevenueSplit{
		ContributorBps: 900_000,
		ProtocolBps:    900_000,
		ResearchBps:    900_000,
		DevelopmentBps: 900_000,
	}
	if _, err := ms.UpdateParams(ctx, &types.MsgUpdateParams{
		Authority: "authority",
		Params:    badParams,
	}); err == nil {
		t.Fatal("expected UpdateParams to reject revenue split summing to 3,600,000")
	}

	// 2. uint64-wrapping split must also be rejected by UpdateParams.
	q := uint64(1) << 62
	wrapParams := types.DefaultParams()
	wrapParams.RevenueSplit = &commontypes.RevenueSplit{
		ContributorBps: q,
		ProtocolBps:    q,
		ResearchBps:    q,
		DevelopmentBps: q + 1_000_000,
	}
	if _, err := ms.UpdateParams(ctx, &types.MsgUpdateParams{
		Authority: "authority",
		Params:    wrapParams,
	}); err == nil {
		t.Fatal("expected UpdateParams to reject uint64-wrapping revenue split")
	}

	// 3. Even if corrupted params were stored directly, DistributeRevenue fails closed.
	k.SetParams(ctx, wrapParams)
	producer := sdk.AccAddress("producer____________").String()
	if _, err := k.DistributeRevenue(ctx, types.SourceBlockProduction, "10000000", producer, ""); err == nil {
		t.Fatal("expected DistributeRevenue to reject corrupted revenue split")
	}

	// 4. Valid params succeed and conserve exact total.
	validParams := types.DefaultParams()
	k.SetParams(ctx, validParams)
	routing, err := k.DistributeRevenue(ctx, types.SourceBlockProduction, "10000007", producer, "")
	if err != nil {
		t.Fatalf("DistributeRevenue failed on valid params: %v", err)
	}
	sum := new(big.Int)
	for _, s := range []string{
		routing.ContributorShare,
		routing.ProtocolShare,
		routing.ResearchShare,
		routing.FounderShare,
		routing.DevelopmentAmount,
	} {
		v, ok := new(big.Int).SetString(s, 10)
		if !ok {
			t.Fatalf("bad integer %q", s)
		}
		sum.Add(sum, v)
	}
	if sum.String() != "10000007" {
		t.Fatalf("revenue split failed conservation: got %s, want 10000007", sum.String())
	}
}
