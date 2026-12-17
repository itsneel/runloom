#!/bin/sh
# Run from server/workflows. A standalone source bundle includes the prepared files.
set -eu
root=../..
fixtures="
deploy/llm-pricing.example.json
examples/ai-decision-modes.json
examples/data-building.json
examples/email-notification.json
examples/employee-onboarding.json
examples/external-api.json
examples/inputs/customer-and-reviewer.json
examples/inputs/greeting.json
examples/inputs/order.json
examples/javascript-transform.json
examples/order-signals.json
examples/parallel-greeting.json
examples/parent-with-parallel-subworkflows.json
examples/parent-with-subworkflow.json
examples/parent-with-two-subworkflows.json
examples/reusable-greeting.json
examples/schedules/hourly-greeting.json
examples/schedules/weekday-greetings.json
examples/typed-prompt.json
spec/schedule.schema.json
"

if [ ! -d "$root/examples" ] && [ ! -f "$root/scripts/check-service-boundaries.mjs" ]; then
    for path in $fixtures; do
        if [ ! -s "testdata/$path" ]; then
            echo "Missing testdata/$path. Run make sync-workflow-testdata in a full checkout before copying server/workflows." >&2
            exit 1
        fi
    done
    exit 0
fi

# Check every input first so a missing source cannot silently use an old copy.
for path in $fixtures; do
    if [ ! -s "$root/$path" ]; then
        echo "Missing or empty workflow test input: $path" >&2
        exit 1
    fi
done

# Parallel test commands may share the same checkout.
for path in $fixtures; do
    src="$root/$path"
    dst="testdata/$path"
    cmp -s "$src" "$dst" && continue
    mkdir -p "$(dirname "$dst")"
    tmp=$(mktemp "$dst.XXXXXX")
    trap 'rm -f "$tmp"' EXIT
    cp "$src" "$tmp"
    mv -f "$tmp" "$dst"
    trap - EXIT
done
