#!/usr/bin/env bash
# Builds each examples/<lang> image and captures every stack's output as <lang>-<stack>.log.
set -euo pipefail

usage() {
	echo "usage: $0 [-o DIR] [lang...]" >&2
	exit 2
}

die() {
	echo "error: $*" >&2
	exit 1
}

valid_name() {
	[[ $1 =~ ^[a-z0-9][a-z0-9-]*$ ]]
}

read_stacks() {
	local lang=$1 stack found=0
	while IFS= read -r stack || [[ -n $stack ]]; do
		[[ -n $stack ]] || continue
		valid_name "$stack" || die "examples/$lang/stacks: invalid stack name '$stack': use lowercase letters, digits and '-'"
		echo "$stack"
		found=1
	done <"$root/examples/$lang/stacks"
	[[ $found -eq 1 ]] || die "examples/$lang/stacks lists no stacks"
}

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
out="$root/test/examples/testdata/native"
timeout=${CAPTURE_TIMEOUT:-120}
[[ $timeout =~ ^[1-9][0-9]*$ ]] || die "CAPTURE_TIMEOUT must be a positive number of seconds"

while getopts ":o:" opt; do
	case $opt in
	o) out=$OPTARG ;;
	*) usage ;;
	esac
done
shift $((OPTIND - 1))

langs=("$@")
if [[ ${#langs[@]} -eq 0 ]]; then
	while IFS= read -r dockerfile; do
		langs+=("$(basename "$(dirname "$dockerfile")")")
	done < <(find "$root/examples" -mindepth 2 -maxdepth 2 -name Dockerfile | LC_ALL=C sort)
	[[ ${#langs[@]} -gt 0 ]] || die "no examples/<lang>/Dockerfile found"
fi

for lang in "${langs[@]}"; do
	valid_name "$lang" || die "invalid language name '$lang': use lowercase letters, digits and '-'"
	[[ -f "$root/examples/$lang/Dockerfile" ]] || die "examples/$lang/Dockerfile not found"
	[[ -f "$root/examples/$lang/stacks" ]] || die "examples/$lang/stacks not found"
	read_stacks "$lang" >/dev/null
done

mkdir -p "$out"

for lang in "${langs[@]}"; do
	image="digest-example-$lang"
	echo "build $image" >&2
	docker build --quiet -t "$image" "$root/examples/$lang" >/dev/null

	read_stacks "$lang" | while IFS= read -r stack; do
		log="$out/$lang-$stack.log"
		echo "capture $lang/$stack" >&2
		container="$image-$stack-$$"
		docker run --rm --init --name "$container" --network none --read-only --tmpfs /tmp \
			--cap-drop ALL --security-opt no-new-privileges --hostname app -e TZ=UTC \
			"$image" "$stack" </dev/null >"$log" 2>&1 &
		run=$!
		(sleep "$timeout" && docker kill "$container" >/dev/null 2>&1 && echo "timeout" >"$log.timeout") </dev/null >/dev/null 2>&1 &
		watchdog=$!
		code=0
		wait "$run" || code=$?
		kill "$watchdog" 2>/dev/null || true
		wait "$watchdog" 2>/dev/null || true
		if [[ -f $log.timeout ]]; then
			rm -f "$log.timeout"
			die "$lang/$stack did not exit within ${timeout}s, see $log"
		fi
		if [[ $stack == *-crash ]]; then
			[[ $code -ne 0 ]] || die "$lang/$stack exited 0, a -crash stack must exit non-zero"
		elif [[ $code -ne 0 ]]; then
			die "$lang/$stack exited $code, see $log"
		fi
	done
done
