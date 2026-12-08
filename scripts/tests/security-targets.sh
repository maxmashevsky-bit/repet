#!/bin/sh
set -eu

repo_root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
make_command=$(command -v "${MAKE:-make}")
mkdir -p "$repo_root/tmp"
work=$(mktemp -d "$repo_root/tmp/security-targets.XXXXXX")
trap 'rm -rf "$work"' 0
trap 'exit 1' HUP INT TERM

bin="$work/bin"
fixture="$work/fixture"
output="$work/output"
log="$work/invocation"
mkdir -p "$bin" "$fixture/services/core" "$fixture/apps/web"
count=0

fail() {
    printf 'FAIL: %s\n' "$*" >&2
    if [ -f "$output" ]; then
        sed -n '1,80p' "$output" >&2
    fi
    exit 1
}

pass() {
    count=$((count + 1))
    printf 'ok %s - %s\n' "$count" "$*"
}

stub() {
    printf '%s\n' \
        '#!/bin/sh' \
        'printf "%s\n" "${0##*/}" "$PWD" "$@" > "$TARGET_TEST_LOG"' \
        'if [ "${0##*/}" = "$TARGET_TEST_FAIL_TOOL" ]; then' \
        '    exit "$TARGET_TEST_EXIT"' \
        'fi' \
        'exit 0' > "$bin/$1"
    chmod +x "$bin/$1"
}

run_target() {
    rm -f "$log"
    status=0
    # The isolated PATH cannot find a real scanner or download helper.
    LC_ALL=C MAKEFLAGS= MFLAGS= GNUMAKEFLAGS= \
        PATH="$bin" TARGET_TEST_LOG="$log" TARGET_TEST_FAIL_TOOL="$2" TARGET_TEST_EXIT="$3" \
        "$make_command" -rR --no-print-directory -f "$repo_root/Makefile" \
        -C "$fixture" GO_SERVICE=./services/core PNPM=pnpm "$1" > "$output" 2>&1 || status=$?
}

for spec in \
    'staticcheck|staticcheck|services/core' \
    'govulncheck|govulncheck|services/core' \
    'gosec|gosec|services/core' \
    'audit|pnpm|apps/web' \
    'sbom|syft|.' \
    'license-check|go-licenses|services/core' \
    'secret-scan|gitleaks|.' \
    'container-scan|trivy|.'
do
    target=${spec%%|*}
    rest=${spec#*|}
    tool=${rest%%|*}
    directory=${rest#*|}

    run_target "$target" "$tool" 0
    [ "$status" -ne 0 ] || fail "$target succeeded without $tool"
    [ ! -f "$log" ] || fail "$target invoked an unexpected tool"
    pass "$target rejects a missing tool"

    stub "$tool"
    run_target "$target" "$tool" 42
    [ "$status" -ne 0 ] || fail "$target swallowed scanner exit 42"
    [ -f "$log" ] || fail "$target did not invoke $tool"
    case $(cat "$output") in
        *'Error 42'*) ;;
        *) fail "$target did not propagate scanner exit 42 to make" ;;
    esac
    case $(cat "$output") in
        *'is not installed'*) fail "$target mislabeled a scanner failure as missing" ;;
    esac
    pass "$target propagates scanner exit 42"

    run_target "$target" "$tool" 0
    [ "$status" -eq 0 ] || fail "$target rejected a successful scanner"
    case "$target" in
        staticcheck|govulncheck|gosec) set -- ./... ;;
        audit) set -- audit --audit-level high ;;
        sbom) set -- . -o spdx-json=sbom.spdx.json ;;
        license-check) set -- check --ignore tutor-platform/services/core ./... ;;
        secret-scan) set -- git --redact --no-banner --log-opts=--all . ;;
        container-scan) set -- fs --exit-code 1 . ;;
    esac
    expected_directory=$(CDPATH= cd -- "$fixture/$directory" && pwd)
    expected=$(printf '%s\n' "$tool" "$expected_directory" "$@")
    [ "$(cat "$log")" = "$expected" ] || fail "$target used an unexpected working directory or arguments"
    pass "$target accepts exit 0 with the expected invocation"
    rm "$bin/$tool"
done

for tool in staticcheck govulncheck gosec pnpm syft go-licenses gitleaks trivy; do
    stub "$tool"
done
for tool in staticcheck govulncheck gosec pnpm syft go-licenses gitleaks trivy; do
    run_target security-checks "$tool" 42
    [ "$status" -ne 0 ] || fail "security-checks swallowed $tool exit 42"
    case $(cat "$output") in
        *'Error 42'*) ;;
        *) fail "security-checks did not reach failing $tool" ;;
    esac
    pass "security-checks rejects $tool exit 42"
done
run_target security-checks '' 0
[ "$status" -eq 0 ] || fail 'security-checks rejected successful scanners'
pass 'security-checks accepts successful scanners'
printf '%s target checks passed; no real scanner was executed.\n' "$count"
