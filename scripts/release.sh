#!/usr/bin/env bash
# gcrun 릴리즈 빌드·발행 스크립트.
#
# .github/workflows/release.yml 에서 v* 태그 푸시 시 호출한다.
# 로컬에서도 그대로 돌려 볼 수 있다:
#
#   TAG=v0.4.0 bash scripts/release.sh          # 빌드 + 체크섬 (발행은 토큰 필요)
#   GH_TOKEN=<token> bash scripts/release.sh    # 빌드 + 발행
#
# 환경 변수
#   TAG            발행할 태그 (기본: $GITHUB_REF_NAME, 없으면 git describe)
#   RELEASES_REPO  발행할 저장소 (기본: $GITHUB_REPOSITORY, 없으면 origin 원경에서 유추)
#   GH_TOKEN       발행 권한 토큰. 비어 있으면 빌드·체크섬까지만 하고 발행은 건너뛴다.
#   DIST           산출물 디렉터리 (기본: dist)
set -euo pipefail

RELEASES_REPO="${RELEASES_REPO:-${GITHUB_REPOSITORY:-}}"
if [ -z "${RELEASES_REPO}" ]; then
  RELEASES_REPO="$(git remote get-url origin 2>/dev/null | sed -E 's#(git@github.com:|https://github.com/)##; s#\.git$##')"
fi
RELEASES_REPO="${RELEASES_REPO:-zitrocy/gcrun}"
DIST="${DIST:-dist}"
TARGETS="darwin/arm64 darwin/amd64 linux/amd64 linux/arm64"

TAG="${TAG:-${GITHUB_REF_NAME:-}}"
if [ -z "${TAG}" ]; then
  TAG="$(git describe --tags --exact-match 2>/dev/null || git describe --tags 2>/dev/null || echo dev)"
fi

case "${TAG}" in
  v*) ;;
  *) echo "::error::태그는 v로 시작해야 합니다 (받은 값: ${TAG})"; exit 1 ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"

echo "== gcrun release =="
echo "  tag           : ${TAG}"
echo "  releases repo : ${RELEASES_REPO}"
echo "  targets       : ${TARGETS}"
echo "  dist          : ${DIST}"
echo

# 1) 테스트
echo "-- go test ./..."
go test ./...

# 2) 크로스 빌드
rm -rf "${DIST}"
mkdir -p "${DIST}"
for t in ${TARGETS}; do
  os="${t%%/*}"
  arch="${t##*/}"
  out="${DIST}/gcrun-${os}-${arch}"
  echo "-- build ${os}/${arch} -> ${out}"
  CGO_ENABLED=0 GOOS="${os}" GOARCH="${arch}" \
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X main.version=${TAG}" \
      -o "${out}" .
  ls -l "${out}"
done

# 3) 체크섬
echo "-- checksums"
( cd "${DIST}" && sha256sum gcrun-* > checksums.txt && cat checksums.txt )

# 4) 릴리즈 노트
NOTES="${DIST}/release-notes.md"
sed -e "s|{{TAG}}|${TAG}|g" -e "s|{{REPO}}|${RELEASES_REPO}|g" \
  .github/release-notes.md > "${NOTES}"
echo "-- release notes: $(wc -l < "${NOTES}") lines"

# 5) 발행
render_homebrew_formula() {
  local version="${TAG#v}"
  local src="${ROOT}/Formula/gcrun.rb"
  local out="${DIST}/gcrun.rb"
  if [ ! -f "${src}" ]; then
    echo "::warning::Formula/gcrun.rb template is missing; skipping Homebrew."
    return 0
  fi
  local sha_darwin_arm64 sha_darwin_amd64 sha_linux_amd64 sha_linux_arm64
  sha_darwin_arm64="$(awk '$2=="gcrun-darwin-arm64"{print $1}' "${DIST}/checksums.txt")"
  sha_darwin_amd64="$(awk '$2=="gcrun-darwin-amd64"{print $1}' "${DIST}/checksums.txt")"
  sha_linux_amd64="$(awk '$2=="gcrun-linux-amd64"{print $1}' "${DIST}/checksums.txt")"
  sha_linux_arm64="$(awk '$2=="gcrun-linux-arm64"{print $1}' "${DIST}/checksums.txt")"
  sed \
    -e "s|{{VERSION}}|${version}|g" \
    -e "s|{{SHA_DARWIN_ARM64}}|${sha_darwin_arm64}|g" \
    -e "s|{{SHA_DARWIN_AMD64}}|${sha_darwin_amd64}|g" \
    -e "s|{{SHA_LINUX_AMD64}}|${sha_linux_amd64}|g" \
    -e "s|{{SHA_LINUX_ARM64}}|${sha_linux_arm64}|g" \
    "${src}" > "${out}"
  echo "-- homebrew formula rendered: ${out}"
}

publish_homebrew_formula() {
  render_homebrew_formula || return 0
  local tap="${HOMEBREW_TAP:-zitrocy/homebrew-tap}"
  if [ -z "${GH_TOKEN:-}" ]; then
    echo "::warning title=Homebrew tap::GH_TOKEN is unset; left the formula in ${DIST}/gcrun.rb and did not touch ${tap}."
    return 0
  fi
  if ! gh repo view "${tap}" >/dev/null 2>&1; then
    echo "::warning title=Homebrew tap::${tap} does not exist (or is not visible). brew install zitrocy/tap/gcrun is coming soon. Formula left at ${DIST}/gcrun.rb."
    return 0
  fi
  local work
  work="$(mktemp -d)"
  if ! gh repo clone "${tap}" "${work}" -- --depth 1 >/dev/null 2>&1; then
    echo "::warning title=Homebrew tap::could not clone ${tap}; skipping formula publish."
    return 0
  fi
  mkdir -p "${work}/Formula"
  cp "${DIST}/gcrun.rb" "${work}/Formula/gcrun.rb"
  git -C "${work}" add Formula/gcrun.rb
  if git -C "${work}" diff --cached --quiet; then
    echo "-- homebrew formula already matches ${tap}"
    return 0
  fi
  git -C "${work}" -c user.name="Chiyoung Choi" -c user.email="zitrocy@gmail.com" \
    commit -m "gcrun ${TAG}" >/dev/null
  if ! git -C "${work}" push >/dev/null 2>&1; then
    echo "::warning title=Homebrew tap::push to ${tap} failed (the release token often cannot write to another repo). Release assets are unaffected."
    return 0
  fi
  echo "-- homebrew formula published to ${tap}"
}

if [ -z "${GH_TOKEN:-}" ]; then
  echo "::warning title=GH_TOKEN 없음::빌드·체크섬은 성공했지만 ${RELEASES_REPO} 로 발행하지 못했습니다. 워크플로에서는 permissions: contents: write 와 GITHUB_TOKEN 이면 충분합니다."
  echo
  echo "발행 건너뜀 — GH_TOKEN 없음. 산출물은 ${DIST}/ 에 있습니다."
  publish_homebrew_formula || true
  exit 0
fi

if gh release view "${TAG}" -R "${RELEASES_REPO}" >/dev/null 2>&1; then
  echo "-- ${TAG} 릴리즈가 이미 있습니다. 자산과 노트를 갱신합니다."
  gh release upload "${TAG}" -R "${RELEASES_REPO}" \
    "${DIST}"/gcrun-* "${DIST}/checksums.txt" --clobber
  gh release edit "${TAG}" -R "${RELEASES_REPO}" --notes-file "${NOTES}" --latest
else
  echo "-- ${TAG} 릴리즈를 새로 발행합니다."
  gh release create "${TAG}" -R "${RELEASES_REPO}" \
    --title "${TAG}" \
    --target main \
    --latest \
    --notes-file "${NOTES}" \
    "${DIST}"/gcrun-* "${DIST}/checksums.txt"
fi

echo
echo "== 발행 결과 =="
gh release view "${TAG}" -R "${RELEASES_REPO}" --json url,assets \
  --jq '.url, (.assets[] | "  \(.name)  \(.size)B  \(.state)")'

# Homebrew formula. Never fails the release: the tap may not exist yet, and the
# default GITHUB_TOKEN cannot push to another repository.
publish_homebrew_formula || echo "::warning::Homebrew formula step returned non-zero; release assets are unaffected."
