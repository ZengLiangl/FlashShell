#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BUILD_DIR="$SCRIPT_DIR/build"
DIST_DIR="$SCRIPT_DIR/dist"
BUILD_PREFS="$SCRIPT_DIR/.build.prefs.local"
WAILS_JSON="$SCRIPT_DIR/wails.json"
APP_NAME="FlashShell"

REUSE_LAST=0
# native | darwin | windows | linux | all（native = 本机 OS，发版常用 darwin+windows）
TARGET="${TARGET:-native}"
MAKE_DMG=0
MAKE_DIST=1
INSTALL_MAC=0
WAILS_CLEAN=0
SKIP_FRONTEND=0

set_default_build_prefs() {
  TARGET=native
  MAKE_DMG=0
  MAKE_DIST=1
  INSTALL_MAC=0
  WAILS_CLEAN=0
  SKIP_FRONTEND=0
}

load_build_prefs() {
  set_default_build_prefs
  if [[ -f "$BUILD_PREFS" ]]; then
    # shellcheck disable=SC1090
    source "$BUILD_PREFS"
  fi
  TARGET="${TARGET:-native}"
}

save_build_prefs() {
  cat >"$BUILD_PREFS" <<EOF
TARGET=$TARGET
MAKE_DMG=$MAKE_DMG
MAKE_DIST=$MAKE_DIST
INSTALL_MAC=$INSTALL_MAC
WAILS_CLEAN=$WAILS_CLEAN
SKIP_FRONTEND=$SKIP_FRONTEND
EOF
  chmod 600 "$BUILD_PREFS"
}

ask_yes_no() {
  local prompt="$1"
  local answer
  read -r -p "$prompt [y/N]: " answer
  case "$answer" in
    [yY] | [yY][eE][sS]) return 0 ;;
    *) return 1 ;;
  esac
}

ask_yes_no_default_yes() {
  local prompt="$1"
  local answer
  read -r -p "$prompt [Y/n]: " answer
  case "$answer" in
    [nN] | [nN][oO]) return 1 ;;
    *) return 0 ;;
  esac
}

yn_label() {
  [[ "$1" -eq 1 ]] && printf '是' || printf '否'
}

print_build_prefs_summary() {
  echo "构建选择（沿用上次）："
  echo "  目标平台: $TARGET"
  echo "  产出到 dist/: $(yn_label "$MAKE_DIST")"
  echo "  macOS DMG: $(yn_label "$MAKE_DMG")"
  echo "  安装到 /Applications: $(yn_label "$INSTALL_MAC")"
  echo "  wails -clean: $(yn_label "$WAILS_CLEAN")"
  echo "  跳过前端构建 (-s): $(yn_label "$SKIP_FRONTEND")"
}

print_usage() {
  cat <<'EOF'
用法: ./build.sh [选项]   （请用 bash 执行：./build.sh 或 bash build.sh，勿 sh build.sh）

  --os <target>     native（默认，本机）| darwin | windows | linux | all
  -r, --reuse-last  沿用上次构建选择，无交互
  -h, --help        显示帮助

示例:
  ./build.sh -r
  ./build.sh --os darwin -r
  ./build.sh --os all -r

产出:
  build/bin/          Wails 构建目录（.gitignore）
  dist/               版本化 DMG / exe / tar.gz（可选）

依赖: Go、Node（建议 ≥20）、wails v2 CLI。
无参数时：若存在 .build.prefs.local 可一键沿用上次选择。
EOF
}

normalize_target() {
  case "$1" in
    native | current) TARGET=native ;;
    darwin | macos | mac) TARGET=darwin ;;
    windows | win) TARGET=windows ;;
    linux) TARGET=linux ;;
    all) TARGET=all ;;
    *)
      echo "未知 --os: $1（可用 native|darwin|windows|linux|all）"
      exit 1
      ;;
  esac
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --os)
        [[ $# -ge 2 ]] || { echo "--os 需要参数"; exit 1; }
        normalize_target "$2"
        shift 2
        ;;
      --os=*)
        normalize_target "${1#--os=}"
        shift
        ;;
      -r | --reuse-last) REUSE_LAST=1; shift ;;
      -h | --help) print_usage; exit 0 ;;
      *)
        echo "未知参数: $1"
        print_usage
        exit 1
        ;;
    esac
  done
}

resolve_build_choices() {
  if [[ $REUSE_LAST -eq 1 ]]; then
    load_build_prefs
    print_build_prefs_summary
    return
  fi
  if [[ -f "$BUILD_PREFS" ]] && ask_yes_no_default_yes "沿用上次全部构建选择"; then
    load_build_prefs
    print_build_prefs_summary
    return
  fi
  set_default_build_prefs
  echo "目标: native | darwin | windows | linux | all（native=本机常用）"
  read -r -p "输入目标 [native]: " ans
  if [[ -n "$ans" ]]; then
    normalize_target "$ans"
  fi
  if ask_yes_no_default_yes "是否复制到 dist/ 并带版本文件名"; then
    MAKE_DIST=1
  else
    MAKE_DIST=0
  fi
  if [[ "$(uname -s)" == Darwin ]]; then
    if ask_yes_no "是否生成 macOS DMG（需 create-dmg）？"; then
      MAKE_DMG=1
    fi
    if ask_yes_no "是否安装到 /Applications/FlashShell.app？"; then
      INSTALL_MAC=1
    fi
  fi
  if ask_yes_no "wails build 加 -clean？"; then
    WAILS_CLEAN=1
  fi
  if ask_yes_no "跳过前端 npm build（仅当已存在 frontend/dist）？"; then
    SKIP_FRONTEND=1
  fi
  if ask_yes_no_default_yes "保存为下次默认？"; then
    save_build_prefs
  fi
}

ensure_go_env() {
  export GOROOT="${GOROOT:-/Users/ll/Documents/workspace/go/go1.25.1}"
  if [[ ! -x "$GOROOT/bin/go" ]]; then
    if command -v go >/dev/null 2>&1; then
      GOROOT="$(go env GOROOT)"
      export GOROOT
    else
      echo "错误: 未找到 Go，请安装或设置 GOROOT"
      exit 1
    fi
  fi
  export PATH="$GOROOT/bin:$PATH"
  export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"
}

ensure_node() {
  if command -v node >/dev/null 2>&1; then
    local major
    major="$(node -p 'process.versions.node.split(".")[0]' 2>/dev/null || echo 0)"
    if [[ "$major" -ge 20 ]]; then
      return 0
    fi
  fi
  if [[ -s "$HOME/.nvm/nvm.sh" ]]; then
    # shellcheck disable=SC1090
    source "$HOME/.nvm/nvm.sh"
    if nvm use 22 >/dev/null 2>&1 || nvm use 20 >/dev/null 2>&1; then
      return 0
    fi
  fi
  echo "错误: 需要 Node ≥20（前端 Vite 构建）。可用 nvm install 22"
  exit 1
}

ensure_wails() {
  if ! command -v wails >/dev/null 2>&1; then
    echo "错误: 未安装 Wails CLI"
    echo "  GOBIN=\$HOME/go/bin go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0"
    exit 1
  fi
}

product_version() {
  if [[ -f "$WAILS_JSON" ]]; then
    python3 -c "import json; print(json.load(open('$WAILS_JSON',encoding='utf-8')).get('info',{}).get('productVersion','').strip())" 2>/dev/null \
      && return 0
  fi
  if git -C "$SCRIPT_DIR" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    local raw
    raw="$(git -C "$SCRIPT_DIR" describe --tags --always --dirty 2>/dev/null || git -C "$SCRIPT_DIR" rev-parse --short HEAD)"
    raw="${raw#v}"
    echo "$raw"
    return 0
  fi
  echo "dev"
}

version_string() {
  local v
  v="$(cd "$SCRIPT_DIR" && product_version)"
  if [[ -n "$v" ]]; then
    echo "$v"
  else
    echo "dev"
  fi
}

host_goos() {
  case "$(uname -s)" in
    Darwin) echo darwin ;;
    Linux) echo linux ;;
    MINGW* | MSYS* | CYGWIN*) echo windows ;;
    *) echo darwin ;;
  esac
}

host_goarch() {
  local u
  u="$(uname -m)"
  case "$u" in
    arm64 | aarch64) echo arm64 ;;
    x86_64 | amd64) echo amd64 ;;
    *) echo arm64 ;;
  esac
}

# 返回多行：goos goarch wails_platform build_name
platform_specs() {
  local want="$1"
  local host_os host_arch
  host_os="$(host_goos)"
  host_arch="$(host_goarch)"

  append_spec() {
    printf '%s %s %s/%s %s\n' "$1" "$2" "$1" "$2" "flashdock-$1-$2"
  }

  if [[ "$want" == native ]]; then
    append_spec "$host_os" "$host_arch"
    return
  fi

  if [[ "$want" == "all" ]]; then
    append_spec darwin arm64
    append_spec windows amd64
    if [[ "$host_os" == linux ]]; then
      append_spec linux amd64
      append_spec linux arm64
    fi
    return
  fi

  case "$want" in
    darwin)
      append_spec darwin arm64
      append_spec darwin amd64
      ;;
    windows) append_spec windows amd64 ;;
    linux)
      append_spec linux amd64
      append_spec linux arm64
      ;;
  esac
}

build_frontend() {
  if [[ $SKIP_FRONTEND -eq 1 ]] && [[ -f "$SCRIPT_DIR/frontend/dist/index.html" ]]; then
    echo "→ 跳过前端（-s），使用已有 frontend/dist"
    return 0
  fi
  echo "→ 安装前端依赖并构建…"
  (
    cd "$SCRIPT_DIR/frontend"
    if [[ -f package-lock.json ]]; then
      npm ci
    else
      npm install
    fi
    export NODE_OPTIONS="${NODE_OPTIONS:---max-old-space-size=4096}"
    npm run build
    test -s dist/index.html
  )
}

wails_build_one() {
  local platform="$1"
  local out_name="$2"
  local ver="$3"
  local args=(-platform "$platform" -ldflags "-s -w -X FlashDock/app.Version=${ver}")
  if [[ $SKIP_FRONTEND -eq 1 ]]; then
    args+=(-s)
  fi
  if [[ $WAILS_CLEAN -eq 1 ]]; then
    args+=(-clean)
  fi
  if [[ "$platform" != "$(host_goos)/$(host_goarch)" ]]; then
    args+=(-o "$out_name")
  fi
  echo "→ wails build ${args[*]}"
  (cd "$SCRIPT_DIR" && wails build "${args[@]}")
}

find_built_app() {
  local pattern="${1:-}"
  local line
  while IFS= read -r line; do
  if [[ -n "$pattern" ]] && [[ ! "$line" =~ $pattern ]]; then
      continue
    fi
    echo "$line"
    return 0
  done < <(find "$SCRIPT_DIR/build/bin" -maxdepth 2 -name "*.app" 2>/dev/null)
}

find_built_exe() {
  local name="$1"
  local p="$SCRIPT_DIR/build/bin/$name"
  if [[ -f "$p.exe" ]]; then
    echo "$p.exe"
    return
  fi
  if [[ -f "$p" ]]; then
    echo "$p"
    return
  fi
  local line
  while IFS= read -r line; do echo "$line"; return 0; done \
    < <(find "$SCRIPT_DIR/build/bin" -maxdepth 3 -name '*.exe' 2>/dev/null)
}

find_built_linux_bin() {
  local name="$1"
  local p="$SCRIPT_DIR/build/bin/$name"
  if [[ -f "$p" ]]; then
    echo "$p"
    return
  fi
  local line
  while IFS= read -r line; do echo "$line"; return 0; done \
    < <(find "$SCRIPT_DIR/build/bin" -maxdepth 2 -type f ! -name '*.json' ! -name '*.app' 2>/dev/null)
}

codesign_mac_app() {
  local app="$1"
  [[ -d "$app" ]] || return 0
  if command -v xattr >/dev/null 2>&1; then
    xattr -cr "$app" 2>/dev/null || true
  fi
  if command -v codesign >/dev/null 2>&1; then
    codesign --force --deep --sign - "$app" 2>/dev/null || true
  fi
}

package_dmg() {
  local app="$1"
  local ver="$2"
  local arch_label="$3"
  [[ -d "$app" ]] || return 0
  if ! command -v create-dmg >/dev/null 2>&1; then
    echo "未安装 create-dmg，跳过 DMG（brew install create-dmg）"
    return 0
  fi
  mkdir -p "$DIST_DIR"
  local app_dir app_base out_name
  app_dir="$(dirname "$app")"
  app_base="$(basename "$app")"
  out_name="FlashShell-${ver}-MacOS-${arch_label}.dmg"
  codesign_mac_app "$app"
  set +e
  create-dmg \
    --volname "FlashShell ${ver}" \
    --window-pos 200 120 \
    --window-size 660 400 \
    --icon-size 100 \
    --icon "$app_base" 180 190 \
    --hide-extension "$app_base" \
    --app-drop-link 480 185 \
    "$DIST_DIR/$out_name" \
    "$app_dir/$app_base"
  local rc=$?
  set -e
  if [[ -f "$DIST_DIR/$out_name" ]]; then
    echo "已生成 $DIST_DIR/$out_name"
    [[ $rc -ne 0 ]] && echo "create-dmg 退出码 $rc，但 DMG 已存在"
  else
    echo "create-dmg 失败，未生成 DMG（可忽略，继续后续平台）"
    return 0
  fi
}

copy_dist_artifact() {
  local kind="$1"
  local src="$2"
  local ver="$3"
  local os_name="$4"
  local arch_name="$5"
  [[ -f "$src" || -d "$src" ]] || return 0
  mkdir -p "$DIST_DIR"
  local out
  case "$kind" in
    exe)
      out="$DIST_DIR/FlashShell-${ver}-${os_name}-${arch_name}.exe"
      cp -f "$src" "$out"
      ;;
    tar)
      out="$DIST_DIR/FlashShell-${ver}-${os_name}-${arch_name}.tar.gz"
      tar -C "$(dirname "$src")" -czf "$out" "$(basename "$src")"
      ;;
    appzip)
      out="$DIST_DIR/FlashShell-${ver}-${os_name}-${arch_name}.zip"
      (cd "$(dirname "$src")" && ditto -c -k --sequesterRsrc --keepParent "$(basename "$src")" "$out")
      ;;
    *) return 0 ;;
  esac
  echo "已复制 $out"
}

install_to_applications() {
  local app="$1"
  [[ -d "$app" ]] || return 0
  local dest="/Applications/${APP_NAME}.app"
  codesign_mac_app "$app"
  echo "→ 安装到 $dest"
  ditto "$app" "$dest"
}

main() {
  parse_args "$@"
  resolve_build_choices
  ensure_go_env
  ensure_node
  ensure_wails

  local version ld_ver
  version="$(version_string)"
  ld_ver="$version"
  echo "FlashShell 构建 version=$version"

  build_frontend
  mkdir -p "$BUILD_DIR" "$DIST_DIR"

  local specs
  specs="$(platform_specs "$TARGET")"
  if [[ -z "$specs" ]]; then
    echo "无匹配平台"
    exit 1
  fi

  local first_mac_app=""
  while read -r goos goarch platform build_name; do
    [[ -n "$goos" ]] || continue
    echo "━━ $platform ($build_name) ━━"
    wails_build_one "$platform" "$build_name" "$ld_ver"

    local os_label arch_label
    case "$goos" in
      darwin) os_label=MacOS ;;
      windows) os_label=Windows ;;
      *) os_label=Linux ;;
    esac
    case "$goarch" in
      arm64) arch_label=Arm64 ;;
      *) arch_label=Amd64 ;;
    esac

    if [[ "$goos" == darwin ]]; then
      local app
      app="$(find_built_app "${build_name}|FlashShell|${APP_NAME}")"
      if [[ -z "$app" ]]; then
        app="$(find_built_app)"
      fi
      if [[ -n "$app" ]]; then
        [[ -z "$first_mac_app" && "$(host_goos)" == darwin ]] && first_mac_app="$app"
        if [[ $MAKE_DIST -eq 1 ]]; then
          copy_dist_artifact appzip "$app" "$version" MacOS "$arch_label"
        fi
        if [[ $MAKE_DMG -eq 1 ]]; then
          package_dmg "$app" "$version" "$arch_label" || true
        fi
      fi
    elif [[ "$goos" == windows ]]; then
      local exe
      exe="$(find_built_exe "$build_name")"
      if [[ -n "$exe" && $MAKE_DIST -eq 1 ]]; then
        copy_dist_artifact exe "$exe" "$version" Windows "$arch_label"
      fi
    elif [[ "$goos" == linux ]]; then
      local bin
      bin="$(find_built_linux_bin "$build_name")"
      if [[ -n "$bin" && $MAKE_DIST -eq 1 ]]; then
        chmod +x "$bin" 2>/dev/null || true
        copy_dist_artifact tar "$bin" "$version" Linux "$arch_label"
      fi
    fi
  done <<<"$specs"

  if [[ $INSTALL_MAC -eq 1 ]]; then
    local install_app="$first_mac_app"
    if [[ -z "$install_app" ]]; then
      install_app="$(find_built_app)"
    fi
    install_to_applications "$install_app"
  fi

  if [[ $REUSE_LAST -eq 0 ]] && [[ ! -f "$BUILD_PREFS" ]]; then
    save_build_prefs
  fi

  echo "完成。Wails 产出: $SCRIPT_DIR/build/bin/"
  ls -la "$SCRIPT_DIR/build/bin" 2>/dev/null || true
  if [[ $MAKE_DIST -eq 1 || $MAKE_DMG -eq 1 ]]; then
    echo "分发包: $DIST_DIR/"
    ls -la "$DIST_DIR" 2>/dev/null || true
  fi
}

main "$@"