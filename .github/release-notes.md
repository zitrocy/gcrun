`gcrun` {{TAG}} 릴리즈입니다. Google Cloud Run을 터미널에서 다루는 TUI로, 기존 `gcloud` 로그인을 그대로 사용합니다.

## {{TAG}}

- CI: `go build`, `go vet`, `go test -race`, golangci-lint, govulncheck.
- `gcloud` 인자(트래픽·IAP SSH·프록시)는 셸에 붙지 않고 argv로 전달하고, 확인 대화상자의 명령은 셸 인용합니다.
- Homebrew formula 템플릿(`Formula/gcrun.rb`)을 `zitrocy/homebrew-tap`에 올리려 합니다. 탭이 없으면 릴리즈는 그대로 성공하고, `brew install zitrocy/tap/gcrun`은 탭을 만든 뒤에 쓸 수 있습니다.

## v0.4.0 — TUI/CLI 코어 MIT 오픈소스

- **소스 공개.** TUI와 CLI(`canary`·`watch`·`advisor`)를 MIT로 공개합니다.
  라이선스 키도, 활성화 절차도, 유료 티어도 없습니다.
- **Chrome 사이드패널은 별도 애드온(Pro)입니다.** 로컬 브릿지(`gcrun serve`)는
  이 저장소에 포함되지 않습니다. 제품 소개: <https://zitrocy.github.io/gcrun-releases/>
- **바이너리는 `gcloud`만 실행합니다.** 열려 있는 포트도, 나가는 텔레메트리도 없습니다.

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

소스에서 빌드:

```sh
git clone https://github.com/{{REPO}}.git && cd gcrun
go build -o gcrun .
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
