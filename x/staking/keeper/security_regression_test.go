package keeper_test

import (
	"math/big"
	"testing"

	"github.com/zerone-chain/zerone/x/staking/keeper"
	"github.com/zerone-chain/zerone/x/staking/types"
)

func TestSecurityRegression_SelfDelegationDoubleWithdrawBlocked(t *testing.T) {
	k, ctx := setupKeeper(t)
	params := k.GetParams(ctx)
	params.MinSelfDelegation = "1000000"
	params.UnbondingPeriod = 10
	k.SetParams(ctx, params)
	ms := keeper.NewMsgServerImpl(k)

	honest := testAddr("sec-honest-101")
	attacker := testAddr("sec-attacker-102")

	if _, err := ms.RegisterValidator(ctx, &types.MsgRegisterValidator{
		Operator: honest, Moniker: "honest", SelfDelegation: "50000000", CommissionBps: 50_000,
	}); err != nil {
		t.Fatalf("register honest failed: %v", err)
	}
	if _, err := ms.RegisterValidator(ctx, &types.MsgRegisterValidator{
		Operator: attacker, Moniker: "attacker", SelfDelegation: "10000000", CommissionBps: 50_000,
	}); err != nil {
		t.Fatalf("register attacker failed: %v", err)
	}

	// Undelegating self-delegation must decrement SelfDelegation to 0
	if _, err := ms.Undelegate(ctx, &types.MsgUndelegate{
		Delegator: attacker, Validator: attacker, Amount: "10000000",
	}); err != nil {
		t.Fatalf("undelegate self failed: %v", err)
	}
	val, _ := k.GetValidator(ctx, attacker)
	if val.SelfDelegation != "0" || val.TotalStake != "0" {
		t.Fatalf("expected SelfDelegation=0 and TotalStake=0 after self undelegate, got self=%s total=%s", val.SelfDelegation, val.TotalStake)
	}
	// Second withdrawal via UpdateValidatorStake(Increase=false) must fail
	if _, err := ms.UpdateValidatorStake(ctx, &types.MsgUpdateValidatorStake{
		Operator: attacker, Amount: "10000000", Increase: false,
	}); err == nil {
		t.Fatal("expected UpdateValidatorStake decrease after full self-undelegate to fail")
	}
}

func TestSecurityRegression_SelfRedelegateAndPostSlashUndelegateBlocked(t *testing.T) {
	k, ctx := setupKeeper(t)
	params := k.GetParams(ctx)
	params.MinSelfDelegation = "1000000"
	params.RedelegationCooldownBlocks = 0
	k.SetParams(ctx, params)
	ms := keeper.NewMsgServerImpl(k)

	valAddr := testAddr("sec-val-103")
	delAddr := testAddr("sec-del-104")

	if _, err := ms.RegisterValidator(ctx, &types.MsgRegisterValidator{
		Operator: valAddr, Moniker: "v", SelfDelegation: "10000000", CommissionBps: 50_000,
	}); err != nil {
		t.Fatalf("register validator failed: %v", err)
	}
	if _, err := ms.Delegate(ctx, &types.MsgDelegate{
		Delegator: delAddr, Validator: valAddr, Amount: "5000000",
	}); err != nil {
		t.Fatalf("delegate failed: %v", err)
	}

	// Self-loop redelegation (Src == Dst) must be rejected
	if _, err := ms.Redelegate(ctx, &types.MsgRedelegate{
		Delegator: delAddr, SrcValidator: valAddr, DstValidator: valAddr, Amount: "5000000",
	}); err == nil {
		t.Fatal("expected self-loop redelegation to be rejected")
	}

	// Slashing 100% of self-delegation must also delete the self Delegation record
	k.SlashValidator(ctx, valAddr, big.NewInt(10_000_000), "double_sign")
	if _, err := ms.Undelegate(ctx, &types.MsgUndelegate{
		Delegator: valAddr, Validator: valAddr, Amount: "10000000",
	}); err == nil {
		t.Fatal("expected post-slash self undelegation to fail")
	}
}
