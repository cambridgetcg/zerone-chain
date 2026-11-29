package keeper_test

import (
	"math/big"
	"testing"

	"github.com/zerone-chain/zerone/x/liquiditypool/keeper"
	"github.com/zerone-chain/zerone/x/liquiditypool/types"
)

func TestSecurity_CalculateSwapOutputRejectsInvalidAndSignBitFeeBps(t *testing.T) {
	reserveIn := big.NewInt(1_000_000)
	reserveOut := big.NewInt(1_000_000)
	tokenIn := big.NewInt(1_000_000)

	// Previously panicked with integer divide-by-zero for feeBps=2_000_000, tokenIn=reserveIn
	out, fee := keeper.CalculateSwapOutput(reserveIn, reserveOut, tokenIn, 2_000_000)
	if out.Sign() != 0 || fee.Sign() != 0 {
		t.Fatalf("expected (0, 0) for feeBps=2_000_000, got (%s, %s)", out, fee)
	}

	// Previously wrapped int64 negative for feeBps=1<<63, draining pool and breaking k' >= k
	outSignBit, feeSignBit := keeper.CalculateSwapOutput(reserveIn, reserveOut, big.NewInt(100_000), uint64(1)<<63)
	if outSignBit.Sign() != 0 || feeSignBit.Sign() != 0 {
		t.Fatalf("expected (0, 0) for sign-bit feeBps, got (%s, %s)", outSignBit, feeSignBit)
	}

	// 100% fee (1_000_000) also returns (0, 0)
	outFull, feeFull := keeper.CalculateSwapOutput(reserveIn, reserveOut, big.NewInt(100_000), 1_000_000)
	if outFull.Sign() != 0 || feeFull.Sign() != 0 {
		t.Fatalf("expected (0, 0) for 100%% feeBps, got (%s, %s)", outFull, feeFull)
	}
}

func TestSecurity_RejectNegativeAddLiquidityLockedPoolAndFullFee(t *testing.T) {
	ms, k, ctx, bk := setupMsgServer(t)

	// 100% fee pool must be rejected by both ValidateBasic and CreatePool
	bk.setBalance(testAuthority, "uzrn", 1_000_000_000_000)
	bk.setBalance(testAuthority, "uatom", 1_000_000_000_000)
	if _, err := ms.CreatePool(ctx, &types.MsgCreatePool{
		Creator:    testAuthority,
		DenomA:     "uzrn",
		DenomB:     "uatom",
		AmountA:    "100000000000",
		AmountB:    "100000000000",
		SwapFeeBps: 1_000_000,
	}); err == nil {
		t.Fatal("expected CreatePool with 100% SwapFeeBps to fail")
	}

	poolId := createTestPool(t, ms, ctx, bk, "uzrn", "uatom", "100000000000", "100000000000")

	// Negative AddLiquidity must be rejected and leave reserves untouched
	_, err := ms.AddLiquidity(ctx, &types.MsgAddLiquidity{
		Sender:  "zrn1attacker",
		PoolId:  poolId,
		AmountA: "-50000000000",
		AmountB: "-50000000000",
	})
	if err == nil {
		t.Fatal("expected negative AddLiquidity to fail")
	}
	pool, _ := k.GetPool(ctx, poolId)
	if pool.ReserveA != "100000000000" || pool.ReserveB != "100000000000" {
		t.Fatalf("pool reserves mutated by rejected negative AddLiquidity: %s / %s", pool.ReserveA, pool.ReserveB)
	}

	// Locked pool must reject AddLiquidity and RemoveLiquidity
	pool.Locked = true
	k.SetPool(ctx, pool)
	if _, err := ms.AddLiquidity(ctx, &types.MsgAddLiquidity{
		Sender:  testAuthority,
		PoolId:  poolId,
		AmountA: "1000",
		AmountB: "1000",
	}); err == nil {
		t.Fatal("expected AddLiquidity on locked pool to fail")
	}
	if _, err := ms.RemoveLiquidity(ctx, &types.MsgRemoveLiquidity{
		Sender:   testAuthority,
		PoolId:   poolId,
		LpTokens: "1000",
	}); err == nil {
		t.Fatal("expected RemoveLiquidity on locked pool to fail")
	}
}
