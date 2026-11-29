package keeper_test

import (
	"testing"

	"github.com/zerone-chain/zerone/x/tokens/types"
)

func TestSecurity_RejectNegativeInitialAndMaxSupply(t *testing.T) {
	_, ctx, msgSrv := setupMsgServer(t)

	if _, err := msgSrv.CreateToken(ctx, &types.MsgCreateToken{
		Creator:       "zrn1creator",
		Name:          "NegInitial",
		Symbol:        "NEGI",
		Decimals:      6,
		InitialSupply: "-1000000",
		MaxSupply:     "1000000",
		Features:      &types.TokenFeatures{Mintable: true},
	}); err == nil {
		t.Fatal("expected CreateToken with negative InitialSupply to fail")
	}

	if _, err := msgSrv.CreateToken(ctx, &types.MsgCreateToken{
		Creator:       "zrn1creator",
		Name:          "NegMax",
		Symbol:        "NEGM",
		Decimals:      6,
		InitialSupply: "0",
		MaxSupply:     "-1",
		Features:      &types.TokenFeatures{Mintable: true},
	}); err == nil {
		t.Fatal("expected CreateToken with negative MaxSupply to fail")
	}
}
