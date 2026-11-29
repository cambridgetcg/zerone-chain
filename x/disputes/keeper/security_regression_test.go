package keeper_test

import (
	"testing"

	"github.com/zerone-chain/zerone/x/disputes/keeper"
	"github.com/zerone-chain/zerone/x/disputes/types"
)

func TestSecurity_RejectSettledDisputeEscalationNoDoubleDrain(t *testing.T) {
	k, ctx, bk, _, kk := setupKeeper(t)
	msgSrv := keeper.NewMsgServerImpl(k)

	victim := testAddr("sec-victim")
	attacker := testAddr("sec-attacker")
	defender := testAddr("sec-defender")
	bk.setBalance(victim, "uzrn", 50_000_000)
	bk.setBalance(attacker, "uzrn", 20_000_000)
	kk.addFact("fact-sec-victim", defender)
	kk.addFact("fact-sec-attacker", defender)

	// Victim escrows 50M uzrn in disputes module
	if _, err := msgSrv.InitiateDispute(ctx, &types.MsgInitiateDispute{
		Challenger: victim,
		TargetType: types.DisputeTargetType_DISPUTE_TARGET_TYPE_FACT,
		TargetId:   "fact-sec-victim",
		Reason:     "victim claim",
		Bond:       "50000000",
	}); err != nil {
		t.Fatalf("victim InitiateDispute failed: %v", err)
	}

	// Attacker opens and settles Tier 1 dispute
	atkResp, err := msgSrv.InitiateDispute(ctx, &types.MsgInitiateDispute{
		Challenger: attacker,
		TargetType: types.DisputeTargetType_DISPUTE_TARGET_TYPE_FACT,
		TargetId:   "fact-sec-attacker",
		Reason:     "attacker claim",
		Bond:       "10000000",
	})
	if err != nil {
		t.Fatalf("attacker InitiateDispute failed: %v", err)
	}

	d, _ := k.GetDispute(ctx, atkResp.DisputeId)
	d.Phase = types.DisputePhase_DISPUTE_PHASE_ARBITRATION
	k.SetDispute(ctx, d)
	for _, arb := range d.Arbiters {
		if _, err := msgSrv.ArbiterVote(ctx, &types.MsgArbiterVote{
			Arbiter:   arb,
			DisputeId: d.Id,
			Vote:      types.ArbiterDecision_ARBITER_DECISION_CHALLENGER,
		}); err != nil {
			t.Fatalf("ArbiterVote failed: %v", err)
		}
	}
	if _, err := msgSrv.SettleDispute(ctx, &types.MsgSettleDispute{
		Authority: k.GetAuthority(),
		DisputeId: d.Id,
	}); err != nil {
		t.Fatalf("SettleDispute failed: %v", err)
	}

	modBalAfterSettle := bk.moduleBalances[types.ModuleName]["uzrn"]
	escCtx := ctx.WithBlockHeight(1000)
	_, err = msgSrv.EscalateDispute(escCtx, &types.MsgEscalateDispute{
		Requester:      attacker,
		DisputeId:      d.Id,
		AdditionalBond: "10000000",
	})
	if err == nil {
		t.Fatal("expected EscalateDispute on SETTLED dispute to fail (prevents escrow double-drain)")
	}
	if bk.moduleBalances[types.ModuleName]["uzrn"] != modBalAfterSettle {
		t.Fatalf("module balance changed after rejected escalation: want %d, got %d",
			modBalAfterSettle, bk.moduleBalances[types.ModuleName]["uzrn"])
	}
}

func TestSecurity_EscalationClearsPriorVotesAndEnforcesMinBond(t *testing.T) {
	k, ctx, bk, _, kk := setupKeeper(t)
	msgSrv := keeper.NewMsgServerImpl(k)

	challenger := testAddr("sec-esc-c")
	defender := testAddr("sec-esc-d")
	bk.setBalance(challenger, "uzrn", 100_000_000)
	kk.addFact("fact-sec-esc", defender)

	resp, err := msgSrv.InitiateDispute(ctx, &types.MsgInitiateDispute{
		Challenger: challenger,
		TargetType: types.DisputeTargetType_DISPUTE_TARGET_TYPE_FACT,
		TargetId:   "fact-sec-esc",
		Reason:     "active dispute",
		Bond:       "1000000",
	})
	if err != nil {
		t.Fatalf("InitiateDispute failed: %v", err)
	}

	d, _ := k.GetDispute(ctx, resp.DisputeId)
	d.CreatedAt = 1
	d.Phase = types.DisputePhase_DISPUTE_PHASE_ARBITRATION
	k.SetDispute(ctx, d)
	for _, arb := range d.Arbiters {
		if _, err := msgSrv.ArbiterVote(ctx, &types.MsgArbiterVote{
			Arbiter:   arb,
			DisputeId: d.Id,
			Vote:      types.ArbiterDecision_ARBITER_DECISION_CHALLENGER,
		}); err != nil {
			t.Fatalf("ArbiterVote failed: %v", err)
		}
	}

	escCtx := ctx.WithBlockHeight(600)
	// Below Tier 2 MinBond (10_000_000) must fail
	if _, err := msgSrv.EscalateDispute(escCtx, &types.MsgEscalateDispute{
		Requester:      challenger,
		DisputeId:      d.Id,
		AdditionalBond: "1",
	}); err == nil {
		t.Fatal("expected EscalateDispute below tier 2 MinBond to fail")
	}

	// Sufficient bond succeeds and clears prior tier votes
	if _, err := msgSrv.EscalateDispute(escCtx, &types.MsgEscalateDispute{
		Requester:      challenger,
		DisputeId:      d.Id,
		AdditionalBond: "10000000",
	}); err != nil {
		t.Fatalf("EscalateDispute with valid bond failed: %v", err)
	}
	if votes := k.GetVotesByDispute(escCtx, d.Id); len(votes) != 0 {
		t.Fatalf("expected prior-tier votes cleared on escalation, got %d stale votes", len(votes))
	}
}
