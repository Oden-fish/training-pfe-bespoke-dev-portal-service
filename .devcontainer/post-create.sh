#!/usr/bin/env bash
# Dev Container を作ったときに 1 回だけ実行する(devcontainer.json の postCreateCommand)。
# 引数: 所有者を直すキャッシュのディレクトリ(Docker の volume は root の所有で作られるため)
set -euo pipefail

# KinD の CLI。バージョンは training-pfe-workshop の versions.env(KIND_VERSION)に合わせる
KIND_VERSION=v0.33.0

echo "==> kind ${KIND_VERSION} をインストールする"
arch="$(dpkg --print-architecture)"
sudo curl -fsSLo /usr/local/bin/kind "https://kind.sigs.k8s.io/dl/${KIND_VERSION}/kind-linux-${arch}"
sudo chmod 0755 /usr/local/bin/kind

for dir in "$@"; do
  echo "==> ${dir} の所有者を $(id -un) にする"
  sudo mkdir -p "${dir}"
  sudo chown -R "$(id -u):$(id -g)" "${dir}"
done

echo "==> Git の認証に GitHub CLI を使う"
if gh auth status >/dev/null 2>&1; then
  gh auth setup-git
else
  echo "警告: GitHub CLI にログインしていません。サーバーで gh auth login を実行してから、" \
    "Dev Containers: Rebuild Container を実行してください(開発環境ガイド 2.6)。" >&2
fi

echo "==> Docker Engine(サーバー側)に接続できるか確認する"
if ! docker version --format 'Docker Engine {{.Server.Version}}'; then
  echo "警告: Docker Engine に接続できません。サーバーのユーザーが docker グループに入っているか確認してください(開発環境ガイド 2.4)。" >&2
fi
