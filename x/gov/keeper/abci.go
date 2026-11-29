package keeper

import (
	"fmt"
	"math/big"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/zerone-chain/zerone/x/gov/types"
)

// BeginBlocker processes automatic stage transitions and tally resolution.
func (k Keeper) BeginBlocker(ctx sdk.Context) {
	currentHeight := uint64(ctx.BlockHeight())
	params := k.GetParams(ctx)

	// 1. Auto-advance "review" LIPs to "last_call" after review_blocks.
	reviewLIPs := k.GetLIPsByStatus(ctx, types.StatusReview)
	for _, lip := range reviewLIPs {
		catCfg := types.GetCategoryConfig(params, lip.Category)
		reviewBlocks := uint64(0)
		if catCfg != nil {
			reviewBlocks = catCfg.ReviewBlocks
		}
		if currentHeight >= lip.ReviewStartedBlock && currentHeight-lip.ReviewStartedBlock >= reviewBlocks {
			lip.Stage = types.StatusLastCall
			lip.LastCallStartedBlock = currentHeight
			k.SetLIP(ctx, lip)

			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.lip_stage_transition",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("from_stage", types.StatusReview),
					sdk.NewAttribute("to_stage", types.StatusLastCall),
					sdk.NewAttribute("block_height", fmt.Sprintf("%d", currentHeight)),
				),
			)
		}
	}

	// 2. Auto-advance "last_call" LIPs to "voting" after discussion_period_blocks.
	lastCallLIPs := k.GetLIPsByStatus(ctx, types.StatusLastCall)
	for _, lip := range lastCallLIPs {
		if currentHeight >= lip.LastCallStartedBlock && currentHeight-lip.LastCallStartedBlock >= params.DiscussionPeriodBlocks {
			lip.Stage = types.StatusVoting
			lip.VotingEndBlock = currentHeight + k.getEffectiveVotingPeriod(ctx, lip, params)
			k.SetLIP(ctx, lip)

			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.lip_stage_transition",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("from_stage", types.StatusLastCall),
					sdk.NewAttribute("to_stage", types.StatusVoting),
					sdk.NewAttribute("block_height", fmt.Sprintf("%d", currentHeight)),
					sdk.NewAttribute("voting_end_block", fmt.Sprintf("%d", lip.VotingEndBlock)),
				),
			)
		}
	}

	// 3. Tally expired voting LIPs.
	votingLIPs := k.GetLIPsByStatus(ctx, types.StatusVoting)
	for _, lip := range votingLIPs {
		if lip.VotingEndBlock > 0 && currentHeight >= lip.VotingEndBlock {
			k.tallyAndResolve(ctx, lip, params)
		}
	}

	// 4. Process research spend proposal expiry.
	k.ProcessResearchSpendExpiry(ctx, currentHeight)

	// 5. Process seat election stage transitions (nominated→expired, discussion→voting).
	k.ProcessSeatElectionExpiry(ctx, currentHeight)

	// 6. Tally expired seat elections.
	k.TallySeatElections(ctx)

	// 7. Check community seat term expiry.
	k.CheckSeatTermExpiry(ctx)

	// 8. Check for long-vacant seats.
	k.CheckSeatVacancy(ctx)

	// 9. Process pending phase transitions (activation delay + condition recheck).
	k.BeginBlockPhaseTransition(ctx)
}

// tallyAndResolve tallies votes and sets the LIP to passed or failed.
func (k Keeper) tallyAndResolve(ctx sdk.Context, lip *types.LIP, params *types.Params) {
	// Phase transition categories use supermajority (66.7%), others use standard (50%).
	var quorumMet, passed bool
	if types.IsPhaseTransitionCategory(lip.Category) {
		quorumMet, passed = k.checkQuorumAndSupermajority(ctx, lip, params)
	} else {
		quorumMet, passed = k.checkQuorumAndSupport(ctx, lip, params)
	}

	if quorumMet && passed {
		lip.Stage = types.StatusPassed
		k.SetLIP(ctx, lip)

		// Category-specific post-pass handling.
		switch lip.Category {
		case types.CategoryParameter:
			if len(lip.ParamChanges) > 0 {
				k.executeParamChanges(ctx, lip)
			}
		case types.CategoryUpgrade:
			if plan, found := k.GetUpgradePlan(ctx, lip.Id); found {
				if uk := k.GetUpgradeKeeper(); uk != nil {
					if err := uk.ScheduleUpgrade(ctx, plan); err != nil {
						k.Logger(ctx).Error("failed to schedule upgrade from LIP",
							"lip_id", lip.Id,
							"upgrade_name", plan.Name,
							"error", err,
						)
					} else {
						ctx.EventManager().EmitEvent(
							sdk.NewEvent("zerone.gov.upgrade_scheduled",
								sdk.NewAttribute("lip_id", lip.Id),
								sdk.NewAttribute("upgrade_name", plan.Name),
								sdk.NewAttribute("height", fmt.Sprintf("%d", plan.Height)),
							),
						)
						k.Logger(ctx).Info("software upgrade scheduled via LIP governance",
							"lip_id", lip.Id, "upgrade_name", plan.Name, "height", plan.Height,
						)
					}
				}
			}
		case types.CategoryPhaseTransition, types.CategoryPhaseRollback:
			// Phase transitions don't execute immediately — enter activation delay.
			k.HandlePhaseTransitionPass(ctx, lip.Id)
		case types.CategoryCreedAmendment:
			// Commitment 19 (the creed is governance-gated): on
			// pass, ship the attached pin payload to x/creed via
			// AnchorPinFromBytes. The LIP id is recorded as the
			// source so the post-launch audit trail names the LIP
			// that authorized every creed amendment.
			if pin, found := k.GetCreedAmendmentPin(ctx, lip.Id); found {
				if ck := k.GetCreedKeeper(); ck != nil {
					if err := ck.AnchorPinFromBytes(ctx, lip.Id, pin.CanonicalHash, pin.CommitmentsJSON); err != nil {
						k.Logger(ctx).Error("failed to anchor creed amendment from passed LIP",
							"lip_id", lip.Id,
							"error", err,
						)
					} else {
						ctx.EventManager().EmitEvent(
							sdk.NewEvent("zerone.gov.creed_amendment_anchored",
								sdk.NewAttribute("lip_id", lip.Id),
								sdk.NewAttribute("canonical_hash", fmt.Sprintf("%x", pin.CanonicalHash)),
								sdk.NewAttribute("creed_commitment", "10,19"),
							),
						)
						k.Logger(ctx).Info("creed amendment anchored via LIP governance",
							"lip_id", lip.Id,
						)
					}
				}
			}
		case types.CategoryAdapterRegistration:
			// Commitment 20 (issuance follows participation): on pass,
			// dispatch to x/substrate_bridge.WriteAdapterFromGov with
			// the adapter spec that was attached to the LIP body.
			//
			// TODO(Phase-1): retrieve the adapter payload attached to
			// this LIP (analogous to GetCreedAmendmentPin for
			// CategoryCreedAmendment), then call:
			//
			//   sbk := k.GetSubstrateBridgeKeeper()
			//   if sbk != nil {
			//       adapterBytes := <retrieve from LIP attachment store>
			//       if err := sbk.WriteAdapterFromGov(ctx, lip.Id, adapterBytes); err != nil {
			//           k.Logger(ctx).Error(...)
			//       }
			//   }
			//
			// The attachment mechanism (MsgAttachAdapterRegistration +
			// SetAdapterRegistrationPayload/GetAdapterRegistrationPayload)
			// mirrors the creed-amendment pin pattern and will be wired
			// in the follow-up plan task when the generic LIP-dispatch
			// mechanism stabilises. Until then, the governance weight
			// and vocabulary are established: a passed LIP of this class
			// is recorded on-chain at the correct quorum bar.
			k.Logger(ctx).Info("adapter_registration LIP passed; dispatch to substrate_bridge pending Phase-1 wiring",
				"lip_id", lip.Id,
			)
			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.adapter_registration_lip_passed",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("creed_commitment", "20"),
					sdk.NewAttribute("dispatch_status", "pending_phase1_wiring"),
				),
			)
		}
	} else {
		lip.Stage = types.StatusFailed
		k.SetLIP(ctx, lip)

		// Notify metadata of failure for phase transition categories.
		if types.IsPhaseTransitionCategory(lip.Category) {
			k.HandlePhaseTransitionFail(ctx, lip.Id)
		}
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent("zerone.gov.lip_tallied",
			sdk.NewAttribute("lip_id", lip.Id),
			sdk.NewAttribute("outcome", lip.Stage),
			sdk.NewAttribute("yes_stake", lip.YesStake),
			sdk.NewAttribute("no_stake", lip.NoStake),
			sdk.NewAttribute("abstain_stake", lip.AbstainStake),
			sdk.NewAttribute("unique_voters", fmt.Sprintf("%d", lip.UniqueVoters)),
			sdk.NewAttribute("quorum_met", fmt.Sprintf("%t", quorumMet)),
		),
	)
}

// checkQuorumAndSupport checks quorum and support thresholds on 1,000,000 BPS scale.
func (k Keeper) checkQuorumAndSupport(ctx sdk.Context, lip *types.LIP, params *types.Params) (quorumMet bool, passed bool) {
	yesBig, _ := new(big.Int).SetString(lip.YesStake, 10)
	if yesBig == nil {
		yesBig = big.NewInt(0)
	}
	noBig, _ := new(big.Int).SetString(lip.NoStake, 10)
	if noBig == nil {
		noBig = big.NewInt(0)
	}
	abstainBig, _ := new(big.Int).SetString(lip.AbstainStake, 10)
	if abstainBig == nil {
		abstainBig = big.NewInt(0)
	}

	totalVoted := new(big.Int).Add(yesBig, noBig)
	totalVoted.Add(totalVoted, abstainBig)

	// Get total bonded stake.
	totalBonded := big.NewInt(0)
	if k.stakingKeeper != nil {
		bondedStr, err := k.stakingKeeper.GetTotalBondedStake(ctx)
		if err == nil {
			if tb, ok := new(big.Int).SetString(bondedStr, 10); ok {
				totalBonded = tb
			}
		}
	}

	// Quorum check: (totalVoted * 1_000_000) / totalBonded >= quorumThresholdBps (exact big.Int comparison)
	if totalBonded.Sign() > 0 {
		actualBps := new(big.Int).Mul(totalVoted, new(big.Int).SetUint64(types.BPSScale))
		actualBps.Div(actualBps, totalBonded)
		quorumMet = actualBps.Cmp(new(big.Int).SetUint64(params.QuorumThresholdBps)) >= 0
	}

	// Support check: (yesStake * 1_000_000) / (yesStake + noStake) >= supportThresholdBps
	yesNoTotal := new(big.Int).Add(yesBig, noBig)
	if yesNoTotal.Sign() > 0 {
		supportBps := new(big.Int).Mul(yesBig, new(big.Int).SetUint64(types.BPSScale))
		supportBps.Div(supportBps, yesNoTotal)
		passed = quorumMet && supportBps.Cmp(new(big.Int).SetUint64(params.SupportThresholdBps)) >= 0
	}

	return quorumMet, passed
}

// checkQuorumAndSupermajority checks quorum and a 66.7% supermajority threshold
// for phase transition proposals.
func (k Keeper) checkQuorumAndSupermajority(ctx sdk.Context, lip *types.LIP, params *types.Params) (quorumMet bool, passed bool) {
	yesBig, _ := new(big.Int).SetString(lip.YesStake, 10)
	if yesBig == nil {
		yesBig = big.NewInt(0)
	}
	noBig, _ := new(big.Int).SetString(lip.NoStake, 10)
	if noBig == nil {
		noBig = big.NewInt(0)
	}
	abstainBig, _ := new(big.Int).SetString(lip.AbstainStake, 10)
	if abstainBig == nil {
		abstainBig = big.NewInt(0)
	}

	totalVoted := new(big.Int).Add(yesBig, noBig)
	totalVoted.Add(totalVoted, abstainBig)

	// Get total bonded stake.
	totalBonded := big.NewInt(0)
	if k.stakingKeeper != nil {
		bondedStr, err := k.stakingKeeper.GetTotalBondedStake(ctx)
		if err == nil {
			if tb, ok := new(big.Int).SetString(bondedStr, 10); ok {
				totalBonded = tb
			}
		}
	}

	// Quorum check: same as standard (33.4%), exact big.Int comparison.
	if totalBonded.Sign() > 0 {
		actualBps := new(big.Int).Mul(totalVoted, new(big.Int).SetUint64(types.BPSScale))
		actualBps.Div(actualBps, totalBonded)
		quorumMet = actualBps.Cmp(new(big.Int).SetUint64(params.QuorumThresholdBps)) >= 0
	}

	// Supermajority: 66.7% of non-abstain votes.
	yesNoTotal := new(big.Int).Add(yesBig, noBig)
	if yesNoTotal.Sign() > 0 {
		supportBps := new(big.Int).Mul(yesBig, new(big.Int).SetUint64(types.BPSScale))
		supportBps.Div(supportBps, yesNoTotal)
		passed = quorumMet && supportBps.Cmp(new(big.Int).SetUint64(types.TransitionSupermajorityBps)) >= 0
	}

	return quorumMet, passed
}

// executeParamChanges applies parameter changes from a passed LIP.
func (k Keeper) executeParamChanges(ctx sdk.Context, lip *types.LIP) {
	logger := k.Logger(ctx)
	router := k.GetParamRouter()

	for _, pc := range lip.ParamChanges {
		if router == nil {
			logger.Error("param router not set, skipping param change",
				"lip_id", lip.Id, "module", pc.Module, "key", pc.Key,
			)
			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.param_change_failed",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("module", pc.Module),
					sdk.NewAttribute("key", pc.Key),
					sdk.NewAttribute("reason", "param router not set"),
				),
			)
			continue
		}

		if err := router.ApplyParamChange(ctx, pc.Module, pc.Key, pc.Value); err != nil {
			logger.Error("param change failed",
				"lip_id", lip.Id, "module", pc.Module, "key", pc.Key, "error", err,
			)
			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.param_change_failed",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("module", pc.Module),
					sdk.NewAttribute("key", pc.Key),
					sdk.NewAttribute("reason", err.Error()),
				),
			)
		} else {
			logger.Info("param change applied",
				"lip_id", lip.Id, "module", pc.Module, "key", pc.Key, "value", pc.Value,
			)
			ctx.EventManager().EmitEvent(
				sdk.NewEvent("zerone.gov.param_change_applied",
					sdk.NewAttribute("lip_id", lip.Id),
					sdk.NewAttribute("module", pc.Module),
					sdk.NewAttribute("key", pc.Key),
					sdk.NewAttribute("value", pc.Value),
				),
			)
		}
	}
}
