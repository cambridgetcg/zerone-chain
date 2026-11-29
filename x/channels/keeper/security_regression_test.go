package keeper_test

import (
	"testing"

	"github.com/zerone-chain/zerone/x/channels/types"
)

func TestSecurity_RejectStaleNonceCloseAndDisputeChannel(t *testing.T) {
	msgSrv, k, ctx, bk := setupMsgServer(t)

	payer := newTestParty("sec-payer")
	receiver := newTestParty("sec-receiver")
	bk.setBalance(payer.Addr, "uzrn", 100_000_000)

	// Channel 1: CloseChannel stale-nonce & same-nonce spent downgrade
	open1, err := msgSrv.OpenChannel(ctx, &types.MsgOpenChannel{
		Payer:         payer.Addr,
		Receiver:      receiver.Addr,
		Deposit:       "5000000",
		TimeoutBlocks: 1000,
	})
	if err != nil {
		t.Fatalf("OpenChannel 1 failed: %v", err)
	}
	_, err = msgSrv.UpdateState(ctx, &types.MsgUpdateState{
		Sender:    receiver.Addr,
		ChannelId: open1.ChannelId,
		Update: &types.ChannelStateUpdate{
			ChannelId:         open1.ChannelId,
			Nonce:             5,
			Spent:             "4000000",
			PayerSignature:    string(signPacked(payer, "state", open1.ChannelId, 5, "4000000")),
			ReceiverSignature: string(signPacked(receiver, "state", open1.ChannelId, 5, "4000000")),
		},
	})
	if err != nil {
		t.Fatalf("UpdateState 1 failed: %v", err)
	}

	// Stale nonce (1 < 5) must be rejected
	_, err = msgSrv.CloseChannel(ctx, &types.MsgCloseChannel{
		Closer:                payer.Addr,
		ChannelId:             open1.ChannelId,
		FinalNonce:            1,
		FinalSpent:            "500000",
		CounterpartySignature: signPacked(receiver, "close", open1.ChannelId, 1, "500000"),
	})
	if err == nil {
		t.Fatal("expected CloseChannel with stale nonce 1 < 5 to fail")
	}

	// Same nonce (5) with lower spent (500_000 < 4_000_000) must be rejected
	_, err = msgSrv.CloseChannel(ctx, &types.MsgCloseChannel{
		Closer:                payer.Addr,
		ChannelId:             open1.ChannelId,
		FinalNonce:            5,
		FinalSpent:            "500000",
		CounterpartySignature: signPacked(receiver, "close", open1.ChannelId, 5, "500000"),
	})
	if err == nil {
		t.Fatal("expected CloseChannel with same nonce and lower spent to fail")
	}

	// Valid cooperative close at nonce 5, spent 4_000_000 succeeds
	_, err = msgSrv.CloseChannel(ctx, &types.MsgCloseChannel{
		Closer:                payer.Addr,
		ChannelId:             open1.ChannelId,
		FinalNonce:            5,
		FinalSpent:            "4000000",
		CounterpartySignature: signPacked(receiver, "close", open1.ChannelId, 5, "4000000"),
	})
	if err != nil {
		t.Fatalf("valid CloseChannel failed: %v", err)
	}

	// Channel 2: DisputeChannel stale-nonce downgrade must be rejected
	open2, err := msgSrv.OpenChannel(ctx, &types.MsgOpenChannel{
		Payer:         payer.Addr,
		Receiver:      receiver.Addr,
		Deposit:       "5000000",
		TimeoutBlocks: 1000,
	})
	if err != nil {
		t.Fatalf("OpenChannel 2 failed: %v", err)
	}
	_, err = msgSrv.UpdateState(ctx, &types.MsgUpdateState{
		Sender:    receiver.Addr,
		ChannelId: open2.ChannelId,
		Update: &types.ChannelStateUpdate{
			ChannelId:         open2.ChannelId,
			Nonce:             5,
			Spent:             "4000000",
			PayerSignature:    string(signPacked(payer, "state", open2.ChannelId, 5, "4000000")),
			ReceiverSignature: string(signPacked(receiver, "state", open2.ChannelId, 5, "4000000")),
		},
	})
	if err != nil {
		t.Fatalf("UpdateState 2 failed: %v", err)
	}

	_, err = msgSrv.DisputeChannel(ctx, &types.MsgDisputeChannel{
		Disputer:       payer.Addr,
		ChannelId:      open2.ChannelId,
		ClaimedNonce:   1,
		ClaimedSpent:   "0",
		ProofSignature: signPacked(receiver, "dispute", open2.ChannelId, 1, "0"),
	})
	if err == nil {
		t.Fatal("expected DisputeChannel with stale nonce 1 < 5 to fail")
	}

	ch2, _ := k.GetChannel(ctx, open2.ChannelId)
	if ch2.Status != types.ChannelStatusOpen || ch2.Spent != "4000000" {
		t.Fatalf("channel 2 state corrupted: status=%s spent=%s", ch2.Status, ch2.Spent)
	}
}
