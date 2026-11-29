package keeper_test

import (
	"math/big"
	"testing"

	"github.com/zerone-chain/zerone/x/bvm/keeper"
	"github.com/zerone-chain/zerone/x/bvm/types"
	"github.com/zerone-chain/zerone/x/bvm/vm"
)

func TestSecurityRegression_ScheduleExecutionSnapshotsCapabilities(t *testing.T) {
	k, ctx, _, mockAuth := setupKeeperWithAuth(t)
	ms := keeper.NewMsgServerImpl(k)

	mockAuth.dids[testDeployer] = "did:zrn:restricted"
	mockAuth.sessions[testDeployer] = mockSession{
		caps:           types.SessionCapabilities{CanTransfer: false, CanStake: false, CanSubmitClaims: false, CanVote: false},
		expiresAtBlock: 500,
	}
	addr := deployContract(t, ms, ctx, testDeployer, simpleBytecode())

	resp, err := ms.ScheduleExecution(ctx, &types.MsgScheduleExecution{
		Scheduler:       testDeployer,
		ContractAddress: addr,
		Condition: &types.ScheduleCondition{
			Condition: &types.ScheduleCondition_BlockInterval{
				BlockInterval: &types.BlockInterval{StartHeight: 105},
			},
		},
	})
	if err != nil {
		t.Fatalf("ScheduleExecution failed: %v", err)
	}
	storedCaps, found := k.GetScheduleCapabilities(ctx, resp.ScheduleId)
	if !found {
		t.Fatal("ScheduleExecution must snapshot caller SessionCapabilities")
	}
	if storedCaps.CanTransfer || storedCaps.CanStake || storedCaps.CanSubmitClaims || storedCaps.CanVote {
		t.Fatalf("expected all restricted caps false, got %+v", storedCaps)
	}
}

func TestSecurityRegression_StaticCallImmutableAcrossDelegateCallAndValue(t *testing.T) {
	ms, k, ctx, bk := setupMsgServer(t)
	bk.setBalance(testDeployer, "uzrn", 100_000_000)
	addr := deployContract(t, ms, ctx, testDeployer, simpleBytecode())

	// StaticCall with non-zero value must be rejected
	if _, err := ms.CallContract(ctx, &types.MsgCallContract{
		Caller: testDeployer, ContractAddress: addr, Value: "1000000", GasLimit: 100_000, StaticCall: true,
	}); err == nil {
		t.Fatal("expected StaticCall with non-zero Value to be rejected")
	}

	// ScheduleContract MaxGas must be capped to MaxScheduledGasPerBlock
	scResp, err := ms.ScheduleContract(ctx, &types.MsgScheduleContract{
		Caller: testDeployer, ContractAddress: addr, ExecuteAtBlock: 120, MaxGas: 999_999_999,
	})
	if err != nil {
		t.Fatalf("ScheduleContract failed: %v", err)
	}
	s, _ := k.GetSchedule(ctx, scResp.ScheduleId)
	if s.MaxGas > types.MaxScheduledGasPerBlock {
		t.Fatalf("expected MaxGas <= %d, got %d", types.MaxScheduledGasPerBlock, s.MaxGas)
	}

	// STATICCALL -> DELEGATECALL -> SSTORE must be rejected
	stateDB := vm.NewMemoryStateDB()
	callee := make([]byte, 20)
	callee[19] = 0xBB
	caller := make([]byte, 20)
	caller[19] = 0xAA
	stateDB.SetCode(callee, []byte{vm.PUSH1, 0x42, vm.PUSH1, 0x01, vm.SSTORE, vm.STOP})
	code := []byte{
		vm.PUSH1, 0, vm.PUSH1, 0, vm.PUSH1, 0, vm.PUSH1, 0,
		vm.PUSH1, 0xBB, vm.PUSH2, 0xC3, 0x50, vm.DELEGATECALL, vm.STOP,
	}
	res := vm.NewInterpreter().Execute(code, &vm.ExecutionContext{
		Caller: make([]byte, 20), Origin: make([]byte, 20), CurrentContract: caller,
		GasLimit: 500_000, Value: big.NewInt(0), Mode: vm.ModeStaticCall, Bytecode: code, ContractBvmVersion: 1,
	}, stateDB, nil)
	if len(res.StateChanges) != 0 {
		t.Fatalf("STATICCALL -> DELEGATECALL must never emit StateChanges, got %d", len(res.StateChanges))
	}
}
