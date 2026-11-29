package keeper_test

import (
	"math"
	"testing"

	"github.com/zerone-chain/zerone/x/gov/keeper"
	"github.com/zerone-chain/zerone/x/gov/types"
)

func TestSecurityRegression_MidVoteUpgradeAttachInvalidVoteAndFreezeWrap(t *testing.T) {
	k, ctx, stakingMock := setupWithStaking(t, "100000000")
	ms := keeper.NewMsgServerImpl(k)

	proposer := "zrn1proposer"
	voter := "zrn1voter"
	stakingMock.delegations[voter] = "10000000"

	subResp, err := ms.SubmitLIP(ctx, &types.MsgSubmitLIP{
		Proposer: proposer, Title: "Upgrade", Description: "d", Category: types.CategoryUpgrade, InitialStake: "10000000000",
	})
	if err != nil {
		t.Fatalf("SubmitLIP failed: %v", err)
	}
	lip, _ := k.GetLIP(ctx, subResp.LipId)
	lip.Stage = types.StatusVoting
	lip.VotingEndBlock = uint64(ctx.BlockHeight()) + 100
	k.SetLIP(ctx, lip)

	// Mid-voting AttachUpgradePlan must be rejected
	if _, err := ms.AttachUpgradePlan(ctx, &types.MsgAttachUpgradePlan{
		Proposer: proposer, LipId: subResp.LipId, UpgradeName: "v99", Height: ctx.BlockHeight() + 50,
	}); err == nil {
		t.Fatal("expected AttachUpgradePlan during StatusVoting to be rejected")
	}

	// Invalid vote option must be rejected and not increment UniqueVoters
	if _, err := ms.CastVote(ctx, &types.MsgCastVote{
		LipId: subResp.LipId, Voter: voter, Option: "garbage",
	}); err == nil {
		t.Fatal("expected invalid vote option to be rejected")
	}
	lipAfter, _ := k.GetLIP(ctx, subResp.LipId)
	if lipAfter.UniqueVoters != 0 {
		t.Fatalf("expected UniqueVoters=0 after invalid vote, got %d", lipAfter.UniqueVoters)
	}

	// DomainFormationFreeze uint64 overflow must be rejected
	if _, err := ms.DomainFormationFreeze(ctx, &types.MsgDomainFormationFreeze{
		Authority: k.GetAuthority(), Domain: "ai", DurationBlocks: math.MaxUint64, Reason: "test",
	}); err == nil {
		t.Fatal("expected overflowing DomainFormationFreeze duration to be rejected")
	}
}
