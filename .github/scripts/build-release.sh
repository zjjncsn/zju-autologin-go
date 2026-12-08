#!/usr/bin/env bash
set -euo pipefail

output_dir=${1:-dist}
mkdir -p -- "$output_dir"

targets=(
  linux/amd64
  linux/arm64
  linux/arm/7
  windows/amd64
  windows/arm64
  darwin/amd64
  darwin/arm64
)

assets=()
for target in "${targets[@]}"; do
  IFS=/ read -r os arch arm_version <<< "$target"
  name="zju-autologin-${os}-${arch}"
  build_env=("GOOS=$os" "GOARCH=$arch" "CGO_ENABLED=0")
  if [[ -n "$arm_version" ]]; then
    build_env+=("GOARM=$arm_version")
    name+="v$arm_version"
  fi
  if [[ "$os" == windows ]]; then
    name+=.exe
  fi

  echo "Building $target as $name"
  env "${build_env[@]}" go build -mod=readonly -trimpath -ldflags '-s -w' -o "$output_dir/$name" .
  assets+=("$name")
done

cp -- LICENSE THIRD_PARTY_NOTICES "$output_dir/"
assets+=(LICENSE THIRD_PARTY_NOTICES)
(cd "$output_dir" && sha256sum -- "${assets[@]}" > SHA256SUMS.txt)
