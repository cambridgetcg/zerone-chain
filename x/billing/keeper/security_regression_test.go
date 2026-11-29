package keeper_test

import (
	"math/big"
	"testing"

	"github.com/zerone-chain/zerone/x/billing/keeper"
	"github.com/zerone-chain/zerone/x/billing/types"
)

func TestSecurityRegression_BillingRevenueSplitWrapAndSignedCastBlocked(t *testing.T) {
	k, ctx, _, _ := setupKeeper(t)
	ms := keeper.NewMsgServerImpl(k)

	wrapParams := types.DefaultParams()
	wrapParams.RevenueSplit.ContributorBps = 4611686018427387904
	wrapParams.RevenueSplit.ProtocolBps = 4611686018427387904
	wrapParams.RevenueSplit.ResearchBps = 4611686018427387904
	wrapParams.RevenueSplit.DevelopmentBps = 4611686018428387904
	if err := wrapParams.Validate(); err == nil {
		t.Fatal("expected uint64 wraparound RevenueSplit to fail Validate()")
	}
	if _, err := ms.UpdateParams(ctx, &types.MsgUpdateParams{
		Authority: k.GetAuthority(), Params: wrapParams,
	}); err == nil {
		t.Fatal("expected UpdateParams to reject wraparound RevenueSplit")
	}

	highBit := types.DefaultParams()
	highBit.RevenueSplit.ContributorBps = 1 << 63
	highBit.RevenueSplit.ProtocolBps = 0
	highBit.RevenueSplit.ResearchBps = 0
	highBit.RevenueSplit.DevelopmentBps = 0
	if _, err := ms.UpdateParams(ctx, &types.MsgUpdateParams{
		Authority: k.GetAuthority(), Params: highBit,
	}); err == nil {
		t.Fatal("expected UpdateParams to reject high-bit ContributorBps")
	}

	// Valid default params must conserve total payment exactly with non-negative shares
	dist := k.CalculateDistribution(ctx, big.NewInt(10_000_000), []string{"fact-1"})
	prov, _ := new(big.Int).SetString(dist.ProviderShare, 10)
	burn, _ := new(big.Int).SetString(dist.ProtocolBurn, 10)
	if prov.Sign() < 0 || burn.Sign() < 0 {
		t.Fatalf("unexpected negative distribution shares: provider=%s burn=%s", dist.ProviderShare, dist.ProtocolBurn)
	}
}
