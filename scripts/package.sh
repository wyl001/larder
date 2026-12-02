#!/usr/bin/env bash
# Package Larder as an installable desktop app.
#
# The script runs the project's quality gates first, then packages the app with
# `go tool mygo build` (the version pinned in go.mod), and finally checks the
# artifacts it produced. It stops at the first failed gate, so a broken build
# never replaces the last good app.
#
# A release ships only after a Developer ID signs it and Apple notarizes it:
# set macos.signingIdentity and macos.notarize in mygo.json, and store the
# notary credentials once with `xcrun notarytool store-credentials <profile>`.
# Without them the app is signed ad hoc and runs on this Mac only; the script
# says so rather than let such a build look ready to publish.
#
# Usage: scripts/package.sh [options]
#
#   -p, --platform <target>   targets to build, comma separated, as the MyGo CLI
#                             takes them: darwin/arm64, darwin/universal,
#                             windows/amd64, linux/amd64 (default: this machine)
#   -o, --out <dir>           output directory (default: "out" in mygo.json)
#       --sign <identity>     macOS signing identity; "-" signs ad hoc
#                             (default: macos.signingIdentity in mygo.json)
#       --skip-tests          skip the unit tests and the race checks
#       --skip-dmg            do not create a macOS disk image
#       --debug               keep development features such as the inspector
#   -h, --help                show this help
#
# Everything can also come from the environment, which the flags override:
# PLATFORM, OUT, SIGN, SKIP_TESTS=1, SKIP_DMG=1, DEBUG=1.
#
# Exit codes: 0 the app is packaged and verified, 1 a gate or the verification
# failed, 2 the script was called wrongly.
#
# Examples:
#   scripts/package.sh                       # this Mac's app and disk image
#   scripts/package.sh -p darwin/universal   # one app for Intel and Apple silicon
#   scripts/package.sh --sign "Developer ID Application: Jane Doe (TEAMID)"

set -euo pipefail

readonly script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
readonly root=$(cd "$script_dir/.." && pwd)

PLATFORM=${PLATFORM:-}
OUT=${OUT:-}
SIGN=${SIGN:-}
SKIP_TESTS=${SKIP_TESTS:-0}
SKIP_DMG=${SKIP_DMG:-0}
DEBUG=${DEBUG:-0}

usage() {
	awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"
}

die() {
	printf '\n错误：%s\n' "$1" >&2
	exit "${2:-1}"
}

info() {
	printf '==> %s\n' "$1"
}

# step runs a named command, prints how long it took, and stops the script when
# it fails. Arguments after the label are the command and its arguments.
step() {
	local label=$1
	shift
	local start=$SECONDS
	printf -- '--- %s\n' "$label"
	if ! "$@"; then
		die "$label 失败"
	fi
	printf '    通过（%ds）\n' "$((SECONDS - start))"
}

# check_gofmt prints the files gofmt would rewrite, and fails when there are any.
check_gofmt() {
	local out
	out=$(go list -f '{{.Dir}}' ./... | while IFS= read -r dir; do gofmt -l "$dir"; done)
	[ -z "$out" ] || {
		printf '%s\n' "$out"
		return 1
	}
}

while [ $# -gt 0 ]; do
	case $1 in
	-p | --platform)
		[ $# -ge 2 ] || die "$1 需要一个值" 2
		PLATFORM=$2
		shift 2
		;;
	-o | --out)
		[ $# -ge 2 ] || die "$1 需要一个值" 2
		OUT=$2
		shift 2
		;;
	--sign)
		[ $# -ge 2 ] || die "$1 需要一个值" 2
		SIGN=$2
		shift 2
		;;
	--skip-tests)
		SKIP_TESTS=1
		shift
		;;
	--skip-dmg)
		SKIP_DMG=1
		shift
		;;
	--debug)
		DEBUG=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "未知选项：$1（--help 查看用法）" 2
		;;
	esac
done

cd "$root"

[ -f go.mod ] || die "在 $root 找不到 go.mod，脚本必须留在项目的 scripts 目录里"
if [ ! -f mygo.json ] && [ ! -f mygo.config.ts ]; then
	die "找不到 mygo.json 或 mygo.config.ts，无法确定应用名、版本和输出目录"
fi
command -v go >/dev/null 2>&1 || die "找不到 go，请先安装 Go"
if [ "$(uname -s)" = Darwin ] && ! command -v codesign >/dev/null 2>&1; then
	die "找不到 codesign，它随 Xcode 命令行工具安装"
fi

# The app's name, version and output directory describe what the build writes,
# so they are read once here and used by the checks below. mygo.config.ts needs
# a JavaScript runtime to evaluate, so only mygo.json is read; a project with a
# TS configuration gets no version check and the CLI's default output directory.
config_value() {
	[ -f mygo.json ] || return 0
	plutil -extract "$1" raw -o - mygo.json 2>/dev/null || true
}

APP_NAME=$(config_value name)
APP_VERSION=$(config_value version)
version_known=0
if [ -n "$APP_VERSION" ]; then
	version_known=1
else
	APP_VERSION=0.1.0
fi
if [ -z "$OUT" ]; then
	OUT=$(config_value out)
	OUT=${OUT:-dist}
fi

# mygo build's own -ldflags override those of GOFLAGS, so a build that relied on
# them would not be the build this script started.
if [ -z "${MYGO_LDFLAGS:-}" ]; then
	case " ${GOFLAGS:-} " in
	*" -ldflags "*) info "注意：GOFLAGS 里的 -ldflags 会被 mygo build 覆盖，需要时改用 MYGO_LDFLAGS" ;;
	esac
fi

printf '项目：%s\n' "$root"
printf '应用：%s %s\n' "${APP_NAME:-（按目录名）}" "$APP_VERSION"
printf '输出：%s/\n' "$OUT"
printf '平台：%s\n' "${PLATFORM:-（本机）}"
if [ "$DEBUG" = 1 ]; then
	printf '构建：调试（保留开发特性）\n'
fi
printf '\n'

# Gates first: they are cheap, and the build replaces the platform directory, so
# a build that ran after a failed test would leave a broken app behind.
info "检查代码质量"
step "gofmt" check_gofmt
#step "go mod tidy -diff" go mod tidy -diff
step "mygo vet" go tool mygo vet .

if [ "$SKIP_TESTS" != 1 ]; then
	info "运行测试"
	step "单元测试" env CGO_ENABLED=0 go test ./...
	step "竞态检查" env CGO_ENABLED=0 go test -race ./internal/...
else
	info "跳过测试（--skip-tests）"
fi

info "打包应用"
build_args=(-platform "${PLATFORM:-$(go env GOOS)/$(go env GOARCH)}" -o "$OUT")
if [ "$SKIP_DMG" = 1 ]; then
	build_args+=(-skip-dmg)
fi
if [ "$DEBUG" = 1 ]; then
	build_args+=(-debug)
fi
if [ -n "$SIGN" ]; then
	build_args+=(-sign "$SIGN")
fi
step "mygo build" go tool mygo build "${build_args[@]}"

info "验证产物"
# The CLI writes one directory per target: <out>/<goos>-<goarch>, such as
# build/darwin-arm64. Every target is checked, so a multi-platform build is
# verified as a whole rather than only its last directory.
targets=${PLATFORM:-$(go env GOOS)/$(go env GOARCH)}
failed=0
lines=()
first_dmg=''

for target in $(printf '%s' "$targets" | tr ',' ' '); do
	goos=${target%%/*}
	goarch=${target#*/}
	dir="$OUT/$goos-$goarch"
	# A web build is one static site, not a directory per architecture.
	if [ "$target" = web ] || [ "$target" = js/wasm ]; then
		goos=web
		dir="$OUT/web"
	fi
	if [ ! -d "$dir" ]; then
		printf '    缺少输出目录 %s\n' "$dir"
		failed=1
		continue
	fi

	if [ "$goos" = darwin ]; then
		app="$dir/${APP_NAME:-$(basename "$root")}.app"
		if [ ! -d "$app" ]; then
			printf '    缺少应用包 %s\n' "$app"
			failed=1
			continue
		fi
		plist="$app/Contents/Info.plist"

		built_version=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist" 2>/dev/null || true)
		if [ "$version_known" = 1 ] && [ -n "$built_version" ] && [ "$built_version" != "$APP_VERSION" ]; then
			printf '    应用包版本 %s 与 mygo.json 的 %s 不一致\n' "$built_version" "$APP_VERSION"
			failed=1
		fi
		if ! codesign --verify --deep --strict "$app" 2>/dev/null; then
			printf '    签名校验失败：%s\n' "$app"
			failed=1
		fi

		# The e2e build tag links the automation plugin, whose socket a release
		# build must not open. The search task checks this the same way, so a
		# packaged app is never a measurement build.
		executable=$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$plist" 2>/dev/null || true)
		bin="$app/Contents/MacOS/$executable"
		if [ -n "$executable" ] && [ -f "$bin" ]; then
			if [ "$(strings -a "$bin" | grep -c MYGO_AUTOMATION || true)" != 0 ]; then
				printf '    发布可执行文件包含自动化插件（e2e 构建混入）：%s\n' "$bin"
				failed=1
			fi
		fi

		dmg=''
		if [ "$SKIP_DMG" != 1 ]; then
			shopt -s nullglob
			for candidate in "$dir"/*-"$APP_VERSION"*.dmg; do
				dmg=$candidate
				break
			done
			shopt -u nullglob
			if [ -z "$dmg" ]; then
				printf '    缺少磁盘映像（%s/*-%s*.dmg）\n' "$dir" "$APP_VERSION"
				failed=1
			elif ! hdiutil verify "$dmg" >/dev/null 2>&1; then
				printf '    磁盘映像校验失败：%s\n' "$dmg"
				failed=1
			fi
		fi

		# An ad hoc signature runs on the Mac that built it only; Gatekeeper
		# blocks the app anywhere else, so say so rather than let the build look
		# ready to publish.
		if codesign -dv "$app" 2>&1 | grep -q 'Signature=adhoc'; then
			printf '    注意：应用为 ad hoc 签名，只能在构建它的 Mac 上直接运行；分发前请设置 macos.signingIdentity 并配置公证\n'
		fi

		lines+=("  $target  应用  $(du -sh "$app" | cut -f1)  $app")
		if [ -n "$dmg" ]; then
			lines+=("  $target  DMG   $(du -sh "$dmg" | cut -f1)  $dmg")
			[ -n "$first_dmg" ] || first_dmg=$dmg
		fi
	else
		lines+=("  $target  $(du -sh "$dir" | cut -f1)  $dir")
	fi
done

if [ "$failed" != 0 ]; then
	die "产物验证失败，见上方信息"
fi

printf '\n完成：\n'
printf '%s\n' "${lines[@]}"
if [ -n "$first_dmg" ]; then
	printf '\nSHA-256：\n'
	shasum -a 256 "$first_dmg" | sed 's/^/  /'
fi