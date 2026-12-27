#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-only
"""Repeatable offline exercises. No SIM, real accounts or update packages.

Requires a populated Go module cache. The optional web run uses the local
Vitest installation. Device acceptance and the isolated Asterisk suite are
separate. Reject missing, renamed or skipped tests, even if go test exits 0.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
SECTIONS = {
    "01–08  Node health and four-stick faults": """
        FourStickIncidentDrill IncidentClearNeedsEvidence RadioTimelineAndHealth IncidentsAreBoundedAndDebounced
        RecoverManagementBeforeRoamingRegistration ManagementRecoveryRequiresIdentityAndNonzeroEpoch
        SearchingDoesNotDropKnownCallWhenCatalogueFails AvailabilityIsolatedDebouncedRecovery
        OptionalHealthInvalidDoesNotDropLine FourStickStaleNotificationsTimeoutsDuplicatesSIMSwapAndReconnect
        RolloutCanaryThenThree RolloutBlocksUnsafeProgress RolloutHoldsOnHealthEvidence
    """,
    "09–16  Profiles, routing and maintenance": """
        SIMRoutingInput SIMProfileMoveWithOpaqueNodeIdentity TransferConfirmationAndForwardingIsolation
        InheritAppearancePreservesIdentity PerSIMCostGuard DataPolicyNeverDefaultsToOff
        FourStickRoamingChangedAfterSelection BatchPolicyNoPartialEdits MaintenanceBoundaryAndJobs
    """,
    "17–24  Household calls, voicemail and recordings": """
        FourStickSimultaneousIncomingCallsAndSelectiveControl FourStickConcurrentDuplexWithDuplicateDeviceCallIDs
        FourStickDirectPCMResumesAndRoutesBytesToSelectedStick ReusableHouseholdPlans
        HouseholdIntercomNeverUsesCell ConsultBridgePrivateAndReversible RingStagesAndPermissions
        TransferDigitsDoNotReachSIM TransferRestoresOriginalLegWhenNewChannelFails VoiceAnswerWaitsForPhones
        VoiceMailboxWorksOfflineAndErasesClips GreetingExcludedFromRecordingAfterBackpressure
        VoicePrivacyAndTimestamps ProtectedRecordingSurvivesFavoriteAndCallDeletion PreflightProtectedCallBatch
    """,
    "25–32  SMS, forwarding receipts and private archives": """
        FourStickSMSCatchupDedupReadSyncAndUncertainSend SimulationExplainsEveryMatchWithoutSending
        ForwardTraceSurvivesRetriesAndDoesNotLeak MessageLibraryAndTimelineScoped SMSForwardBatchIsolation
        ReceiptProjection Details LibraryQueries ArchiveCannotForgeIngestion
    """,
}
PACKAGES = ("communication", "httpapi", "rustsimbt", "siphub", "smsclass", "smstrace", "store")
WEB_TESTS = ("household-audio", "sim-policies", "sms-library", "sms-timeline",
             "recording-playback-refresh", "node-communications")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--race", action="store_true", help="also enable the Go race detector")
    parser.add_argument("--web", action="store_true", help="also run local component and policy tests")
    args = parser.parse_args()
    tests = [test for names in SECTIONS.values() for test in names.split()]
    # Explicit test names, no live hardware discovery or network fallback.
    cmd = ["go", "test", "-json", "-count=1", "-timeout=3m"]
    if args.race:
        cmd.append("-race")
    cmd += ["-run", "^Test(" + "|".join(tests) + ")$"]
    cmd += ["./internal/" + pkg for pkg in PACKAGES]
    env = dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off", npm_config_offline="true")
    result = subprocess.run(cmd, cwd=ROOT, env=env, stdout=subprocess.PIPE, check=False)
    passed, failed = set(), set()
    for raw in result.stdout.splitlines():
        event = json.loads(raw)
        name = event.get("Test", "")
        action = event.get("Action")
        if name and action == "pass" and "/" not in name:
            passed.add(name.removeprefix("Test"))
        elif action in {"fail", "skip", "build-fail"}:
            failed.add(name or event.get("Package", "build"))
    for label, names in SECTIONS.items():
        required = set(names.split())
        print(f"{label}   {len(required & passed)}/{len(required)}", flush=True)
        failed.update("Test" + name for name in required - passed)
    if failed or result.returncode:
        print("Failed, missing or skipped:", *sorted(failed), file=sys.stderr)
        print("Rerun go test with -v on the affected package for local details.", file=sys.stderr)
        return 1
    if args.web:
        files = ["runtime-tests/" + name + ".test.ts" for name in WEB_TESTS]
        for filename in files:
            if not (ROOT / "web" / filename).is_file():
                raise SystemExit("Missing test file: " + filename)
        subprocess.run(["node", "node_modules/vitest/vitest.mjs", "run", *files],
                       cwd=ROOT / "web", env=env, check=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
