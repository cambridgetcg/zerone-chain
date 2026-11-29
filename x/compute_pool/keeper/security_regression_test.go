package keeper_test

import (
	"math"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/zerone-chain/zerone/x/compute_pool/keeper"
	"github.com/zerone-chain/zerone/x/compute_pool/types"
)

func TestSecurityRegression_ComputePoolUint64WrapAroundBlocked(t *testing.T) {
	k, ctx, bk := setupKeeperAtHeight(t, 100)
	p := types.DefaultParams()
	p.MinProviderStake = "1000000"
	p.MaxPricePerCu = "1000000"
	p.PriceChangeDelayBlocks = math.MaxUint64 - 50
	p.ProviderUnbondingBlocks = math.MaxUint64 - 50
	p.HeartbeatIntervalBlocks = math.MaxUint64 - 50
	k.SetParams(ctx, p)
	ms := keeper.NewMsgServerImpl(k)

	prov := testAddr(101)
	provAcc, err := sdk.AccAddressFromBech32(prov)
	if err != nil {
		t.Fatalf("invalid test addr: %v", err)
	}
	bk.setBalance(provAcc, "uzrn", sdkmath.NewInt(50_000_000))

	if _, err := ms.RegisterProvider(ctx, &types.MsgRegisterProvider{
		Sender: prov, ServiceType: "inference", Endpoint: "https://node.local", PricePerCu: "100", Stake: "10000000",
	}); err != nil {
		t.Fatalf("RegisterProvider failed: %v", err)
	}
	if _, err := ms.UpdatePrice(ctx, &types.MsgUpdatePrice{Sender: prov, NewPrice: "999999"}); err != nil {
		t.Fatalf("UpdatePrice failed: %v", err)
	}
	got, _ := k.GetProvider(ctx, prov)
	if got.PriceChangeAt < uint64(ctx.BlockHeight()) {
		t.Fatalf("PriceChangeAt wrapped below current height: %d", got.PriceChangeAt)
	}

	// Unbonding with huge ProviderUnbondingBlocks must NOT complete on next block
	if _, err := ms.UnregisterProvider(ctx, &types.MsgUnregisterProvider{Sender: prov}); err != nil {
		t.Fatalf("UnregisterProvider failed: %v", err)
	}
	ctx101 := ctx.WithBlockHeight(101)
	if err := k.BeginBlocker(ctx101); err != nil {
		t.Fatalf("BeginBlocker failed: %v", err)
	}
	if _, stillExists := k.GetProvider(ctx101, prov); !stillExists {
		t.Fatal("unbonding provider was prematurely refunded/deleted due to uint64 wraparound")
	}
}
