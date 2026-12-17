#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Captures systemctl and journalctl output for the parser tests. Run as
# root on a disposable systemd host: capture-systemd.sh <out-dir>.
# It makes three transient units and removes them again.
set -eu
out=$1
mkdir -p "$out"
export LC_ALL=C TZ=UTC

props=Id,Description,LoadState,ActiveState,SubState,Result,ExecMainCode,ExecMainStatus,ExecMainPID,MainPID,NRestarts,ActiveEnterTimestamp,InactiveEnterTimestamp,StateChangeTimestamp,UnitFileState
timer=TimersCalendar,TimersMonotonic,LastTriggerUSec,NextElapseUSecRealtime,Unit

systemd-run --quiet --unit=wargo-fixture-fail --property=Type=oneshot /bin/sh -c 'echo starting; echo "config missing" >&2; exit 1' || true
systemd-run --quiet --unit=wargo-fixture-kill /bin/sleep 600
sleep 1
systemctl kill -s KILL wargo-fixture-kill.service
systemd-run --quiet --on-calendar='*-*-* 03:00:00' --unit=wargo-fixture-timer /bin/true
sleep 2

systemctl list-units --all --plain --no-legend --no-pager --type=service,timer,socket > "$out/list-units.txt"
systemctl list-units --all --plain --no-legend --no-pager --type=service,timer,socket --state=failed > "$out/list-failed.txt"
systemctl show -p "$props" -- wargo-fixture-fail.service wargo-fixture-kill.service systemd-journald.service > "$out/show-list.txt"
systemctl show -p "$props" -- wargo-fixture-fail.service > "$out/show-failed.txt"
systemctl show -p "$props" -- wargo-fixture-kill.service > "$out/show-signal.txt"
systemctl show -p "$props,$timer" -- wargo-fixture-timer.timer > "$out/show-timer.txt"
systemctl show -p "$props" -- wargo-fixture-nope.service > "$out/show-notfound.txt"
journalctl --no-pager --quiet --output=json --output-fields=MESSAGE,PRIORITY,SYSLOG_IDENTIFIER,SYSLOG_FACILITY \
	--reverse --lines=20 --unit=wargo-fixture-fail.service > "$out/journal.json"
systemctl --version | head -1 > "$out/VERSION"

systemctl stop wargo-fixture-timer.timer 2>/dev/null || true
systemctl reset-failed wargo-fixture-fail.service wargo-fixture-kill.service wargo-fixture-timer.service 2>/dev/null || true
sed -i "s/$(hostname)/host/g" "$out"/*
