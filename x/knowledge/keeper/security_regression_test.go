package keeper_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/zerone-chain/zerone/x/knowledge/types"
)

func TestAggregateVerificationResult_NoUint64StakeOverflow(t *testing.T) {
	k, ctx, _, sk := setupKnowledgeTestFull(t)

	params := types.DefaultParams()
	params.AgentVerificationBonusBps = 0
	params.MinVerifiers = 3
	params.MinHeadcountAgreement = 3
	require.NoError(t, k.SetParams(ctx, &params))

	halfPlus := (uint64(1) << 63) + 100
	sk.addValidator("val_reject_1", halfPlus, "bonded")
	sk.addValidator("val_reject_2", halfPlus, "bonded")
	sk.addValidator("val_accept_1", 500, "bonded")
	sk.addValidator("val_accept_2", 500, "bonded")
	sk.addValidator("val_accept_3", 500, "bonded")

	round := &types.VerificationRound{
		ClaimId: "claim-stake-overflow-regression",
		Reveals: []*types.RevealEntry{
			{Verifier: "val_reject_1", Vote: "reject"},
			{Verifier: "val_reject_2", Vote: "reject"},
			{Verifier: "val_accept_1", Vote: "accept"},
			{Verifier: "val_accept_2", Vote: "accept"},
			{Verifier: "val_accept_3", Vote: "accept"},
		},
	}

	res, err := k.AggregateVerificationResult(ctx, round)
	require.NoError(t, err)
	// With arbitrary-precision stake tallying, the ~0% stake accept coalition
	// can never wrap totalVoteStake and hijack the verdict.
	require.NotEqual(t, types.Verdict_VERDICT_ACCEPT, res.Verdict)
	require.Equal(t, types.Verdict_VERDICT_INCONCLUSIVE, res.Verdict)
}

func TestComputeTrainingValueWeight_NoHardeningOrBaseOverflow(t *testing.T) {
	k, ctx, _, _ := setupKnowledgeTestFull(t)

	for _, count := range []uint64{
		40,
		368_934_881_474_192, // previously wrapped 50_000 * count mod 2^64 below 3_000_000
		math.MaxUint64,
	} {
		factID := "fact-tvw-overflow"
		k.SetFact(ctx, &types.Fact{
			Id:                              factID,
			Domain:                          "mathematics",
			Status:                          types.FactStatus_FACT_STATUS_VERIFIED,
			CorroborationCount:              count,
			SubmitterCalibrationSnapshotBps: 1_000_000,
			AxiomDistance:                   0,
		})
		tvw := k.ComputeTrainingValueWeight(ctx, factID)
		require.Equal(t, uint64(3_000_000), tvw.HardeningMultiplier, "count=%d must hit 3x cap without wrapping", count)
		require.Greater(t, tvw.Final, uint64(0), "count=%d must not wrap Final to zero", count)
	}
}
