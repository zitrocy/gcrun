`gcrun` {{TAG}} 릴리즈입니다. Google Cloud Run을 터미널에서 다루는 TUI로, 기존 `gcloud` 로그인을 그대로 사용합니다.

## 설치

```sh
# macOS (Apple Silicon)
curl -L -o gcrun https://github.com/{{REPO}}/releases/download/{{TAG}}/gcrun-darwin-arm64 && chmod +x gcrun

# macOS (Intel)
curl -L -o gcrun https://github.com/{{REPO}}/releases/download/{{TAG}}/gcrun-darwin-amd64 && chmod +x gcrun

# Linux (x86_64)
curl -L -o gcrun https://github.com/{{REPO}}/releases/download/{{TAG}}/gcrun-linux-amd64 && chmod +x gcrun

# Linux (arm64)
curl -L -o gcrun https://github.com/{{REPO}}/releases/download/{{TAG}}/gcrun-linux-arm64 && chmod +x gcrun
```

## 체크섬

```sh
curl -LO https://github.com/{{REPO}}/releases/download/{{TAG}}/checksums.txt
sha256sum -c checksums.txt
```

## 참고

- 요구 사항: `gcloud` CLI + Cloud Run 조회 권한.
- macOS에서 브라우저로 직접 받은 파일은 격리 속성 때문에 막힐 수 있습니다: `xattr -d com.apple.quarantine ./gcrun` (터미널 `curl`로 받으면 해당 없음).
- 모든 바이너리는 `CGO_ENABLED=0`, `-trimpath`로 크로스 빌드되었고, 버전 정보는 이 태그로 주입됩니다.
