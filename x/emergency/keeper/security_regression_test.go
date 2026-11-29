package keeper_test

import (
	"testing"

	"github.com/zerone-chain/zerone/x/emergency/keeper"
	"github.com/zerone-chain/zerone/x/emergency/types"
)

func TestSecurity_RejectFalseApproveDuringPrecommit(t *testing.T) {
	k, staking, ctx := setupKeeper(t)
	g1 := "zrn1guardian1"
	staking.addGuardian(g1, "1000000000")
	msgSvr := keeper.NewMsgServerImpl(k)

	// 1) Halt ceremony: prevote YES -> precommit with Approve:false MUST fail and NOT halt
	haltResp, err := msgSvr.ProposeHalt(ctx, &types.MsgProposeHalt{Proposer: g1, Reason: "sec test"})
	if err != nil {
		t.Fatalf("ProposeHalt failed: %v", err)
	}
	if _, err := msgSvr.VoteHalt(ctx, &types.MsgVoteHalt{Voter: g1, ProposalId: haltResp.ProposalId, Approve: true}); err != nil {
		t.Fatalf("VoteHalt prevote failed: %v", err)
	}
	if _, err := msgSvr.VoteHalt(ctx, &types.MsgVoteHalt{Voter: g1, ProposalId: haltResp.ProposalId, Approve: false}); err == nil {
		t.Fatal("expected VoteHalt precommit with Approve=false to be rejected")
	}
	if k.GetEmergencyStatus(ctx) == types.StatusHalted {
		t.Fatal("chain must NOT halt from an Approve=false precommit vote")
	}

	// Finalize halt with Approve=true
	if _, err := msgSvr.VoteHalt(ctx, &types.MsgVoteHalt{Voter: g1, ProposalId: haltResp.ProposalId, Approve: true}); err != nil {
		t.Fatalf("VoteHalt precommit true failed: %v", err)
	}

	// 2) Revert ceremony: prevote YES -> precommit with Approve:false MUST fail
	revResp, err := msgSvr.ProposeRevert(ctx, &types.MsgProposeRevert{
		Proposer:       g1,
		RevertToHeight: 95,
		Justification:  "sec test revert",
	})
	if err != nil {
		t.Fatalf("ProposeRevert failed: %v", err)
	}
	if _, err := msgSvr.VoteRevert(ctx, &types.MsgVoteRevert{Voter: g1, ProposalId: revResp.ProposalId, Approve: true}); err != nil {
		t.Fatalf("VoteRevert prevote failed: %v", err)
	}
	if _, err := msgSvr.VoteRevert(ctx, &types.MsgVoteRevert{Voter: g1, ProposalId: revResp.ProposalId, Approve: false}); err == nil {
		t.Fatal("expected VoteRevert precommit with Approve=false to be rejected")
	}
	if k.GetEmergencyStatus(ctx) == types.StatusReverting {
		t.Fatal("chain must NOT enter reverting state from an Approve=false precommit vote")
	}
}

func TestSecurity_RejectCurrentAndFutureRevertHeight(t *testing.T) {
	k, staking, ctx := setupKeeper(t)
	g1 := "zrn1guardian1"
	staking.addGuardian(g1, "1000000000")
	msgSvr := keeper.NewMsgServerImpl(k)

	// Halt the chain first (ctx height is 100)
	haltResp, _ := msgSvr.ProposeHalt(ctx, &types.MsgProposeHalt{Proposer: g1, Reason: "halt"})
	_, _ = msgSvr.VoteHalt(ctx, &types.MsgVoteHalt{Voter: g1, ProposalId: haltResp.ProposalId, Approve: true})
	_, _ = msgSvr.VoteHalt(ctx, &types.MsgVoteHalt{Voter: g1, ProposalId: haltResp.ProposalId, Approve: true})

	for _, badHeight := range []uint64{0, 100, 101, 999999} {
		if _, err := msgSvr.ProposeRevert(ctx, &types.MsgProposeRevert{
			Proposer:       g1,
			RevertToHeight: badHeight,
			Justification:  "invalid target height",
		}); err == nil {
			t.Fatalf("expected ProposeRevert to height %d at block 100 to fail", badHeight)
		}
	}
}
