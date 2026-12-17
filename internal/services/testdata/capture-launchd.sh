#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-only
# Captures launchctl print output for the parser tests: capture-launchd.sh
# <out-dir>. It loads four throwaway jobs into the user's GUI domain from a
# temporary folder and removes them again.
set -eu
out=$1
mkdir -p "$out"
uid=$(id -u)
dom=gui/$uid
tmp=$(mktemp -d)
trap 'for l in fail kill cal int; do launchctl bootout $dom/dev.wargo.fixture-$l 2>/dev/null || true; done; rm -rf "$tmp"' EXIT

job() { # label, extra plist keys, program arguments...
	label=$1 keys=$2
	shift 2
	args=""
	for a in "$@"; do args="$args<string>$a</string>"; done
	cat > "$tmp/$label.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$label</string>
<key>ProgramArguments</key><array>$args</array>
<key>StandardOutPath</key><string>$tmp/$label.out</string>
<key>StandardErrorPath</key><string>$tmp/$label.err</string>
$keys
</dict></plist>
PLIST
	launchctl bootstrap "$dom" "$tmp/$label.plist"
}

job dev.wargo.fixture-fail "<key>RunAtLoad</key><true/>" /bin/sh -c "echo starting; echo config missing >&2; exit 1"
job dev.wargo.fixture-kill "<key>RunAtLoad</key><true/>" /bin/sleep 600
job dev.wargo.fixture-cal "<key>StartCalendarInterval</key><dict><key>Hour</key><integer>3</integer><key>Minute</key><integer>0</integer></dict>" /usr/bin/true
job dev.wargo.fixture-int "<key>StartInterval</key><integer>3600</integer>" /usr/bin/true
sleep 2
launchctl kill SIGKILL "$dom/dev.wargo.fixture-kill"
sleep 1

for l in fail kill cal int; do
	launchctl print "$dom/dev.wargo.fixture-$l" > "$out/job-$l.txt"
done
# A domain lists every job on the machine. Keep its services block with
# only the fixture jobs and the first three Apple jobs.
services() {
	awk '/^\tservices = \{/ { print; inblk = 1; next }
		inblk && /^\t\}/ { print; inblk = 0; next }
		inblk && /dev\.wargo\.fixture/ { print; next }
		inblk && /com\.apple\./ && apple < 3 { print; apple++ }'
}
launchctl print "$dom" | services > "$out/domain-gui.txt"
launchctl print system | services > "$out/domain-system.txt"
sw_vers -productVersion > "$out/VERSION"
# Empty the environment blocks (they hold this user's variables) and scrub
# the user name, uid and temporary folder.
for f in "$out"/job-*.txt; do
	awk '/^\t(inherited |default )?environment = \{/ { print; skip = 1; next }
		skip && /^\t\}/ { skip = 0 }
		!skip' "$f" > "$f.tmp" && mv "$f.tmp" "$f"
done
sed -i '' -e "s#$tmp#/tmp/wargo-fixture#g" -e "s#$HOME#/Users/tester#g" -e "s#/$uid#/501#g" -e "s#$(id -un)#tester#g" "$out"/*
