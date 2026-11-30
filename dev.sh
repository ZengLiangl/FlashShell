#!/bin/bash

# FlashDock 开发脚本

# 避免 GOROOT（如 mod 缓存 toolchain）与 PATH 中 go 版本不一致导致 compile 报错
export GOROOT="${GOROOT:-/Users/ll/Documents/workspace/go/go1.25.1}"
export PATH="$GOROOT/bin:$PATH"
export GOTOOLCHAIN="${GOTOOLCHAIN:-local}"

echo "启动 FlashDock 开发模式..."

# 检查 Wails 是否安装
if ! command -v wails &> /dev/null; then
    echo "错误: Wails 未安装"
    echo "请运行: go install github.com/wailsapp/wails/v2/cmd/wails@latest"
    exit 1
fi

# 检查前端依赖
if [ ! -d "frontend/node_modules" ]; then
    echo "安装前端依赖..."
    cd frontend
    npm install
    cd ..
fi

# 启动开发模式
echo "启动开发服务器..."
wails dev