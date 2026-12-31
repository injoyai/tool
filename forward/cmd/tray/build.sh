#!/bin/sh
set -e

CDPATH= cd "$(dirname "$0")"
name="forward"
GOOS=windows GOARCH=amd64 go build -v -buildmode=exe -ldflags="-H windowsgui -w -s" -o "$name.exe" .
echo "$name 编译完成..."
upx -9 "$name.exe"
echo "压缩完成..."
i upload minio "$name.exe"
sleep 2
