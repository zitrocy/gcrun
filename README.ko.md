![gcrun — Cloud Run, from your terminal](assets/readme-header.png)

# gcrun — Cloud Run 터미널 UI

Google Cloud Run을 터미널에서 빠르게 다루는 TUI입니다. 서비스·리비전·트래픽·로그·YAML을
살펴보고, 리비전 사이로 트래픽을 옮기고, 가드가 걸린 카나리 배포까지 터미널을 벗어나지 않고
할 수 있습니다. 인증은 기존 `gcloud` 로그인을 그대로 씁니다.

[English README](README.md)

`gcon` 계열 도구의 세 가지 불편을 정면으로 고쳤습니다.

- **Esc로는 절대 종료되지 않습니다.** Esc는 항상 한 단계 뒤로만 갑니다. 종료는 최상위에서 `q` 또는 `Ctrl+C`.
- **`?` 도움말이 충실합니다.** 화면별 키 전부를 그룹으로 정리.
- **전용 로그 뷰어.** 실시간 tail, 심각도 필터, 검색 하이라이트, 줄바꿈/타임스탬프 토글.

![gcrun 투어](assets/shots/gcrun-tour.gif)

**MIT 라이선스이고, 라이선스 키도 유료 티어도 텔레메트리도 없습니다.**
TUI와 CLI(`canary`·`watch`·`advisor`)는 전부 이 저장소에 있고 무료입니다.

GCP 콘솔 옆에 붙는 Chrome 사이드패널은 **별도 애드온(`gcrun Pro`)** 이며
이 저장소에 들어 있지 않습니다. [Chrome 사이드패널 (Pro)](#chrome-사이드패널-pro)를 보세요.

## 요구 사항

- Go 1.26.11+ (소스에서 빌드할 때만)
- Google Cloud CLI(`gcloud`) — Cloud Run 조회 권한이 있는 계정으로 로그인
- (선택) bastion 진입: `roles/iap.tunnelResourceAccessor`, OS Login, IAP 방화벽(`35.235.240.0/20:22`)

## 설치

macOS/Linux(arm64·amd64) 바이너리와 `checksums.txt`를 릴리즈에 올립니다.

```sh
# macOS (Apple Silicon)
curl -L -o gcrun https://github.com/zitrocy/gcrun/releases/latest/download/gcrun-darwin-arm64 && chmod +x gcrun
sudo mv gcrun /usr/local/bin/

# Linux (x86_64)
curl -L -o gcrun https://github.com/zitrocy/gcrun/releases/latest/download/gcrun-linux-amd64 && chmod +x gcrun
sudo mv gcrun /usr/local/bin/
```

### Homebrew

```sh
brew install zitrocy/tap/gcrun
```

macOS·Linux, Apple Silicon(arm64)·Intel(amd64) 모두 릴리즈 바이너리를 그대로
설치합니다(로컬 빌드 없음). 릴리즈마다 `Formula/gcrun.rb`가
[`zitrocy/homebrew-tap`](https://github.com/zitrocy/homebrew-tap) 탭에 올라가므로
`brew update && brew upgrade gcrun`으로 갱신됩니다. 탭을 먼저 걸어도 됩니다:
`brew tap zitrocy/tap && brew install gcrun`.

소스에서 빌드:

```sh
git clone https://github.com/zitrocy/gcrun.git && cd gcrun
go build -o gcrun .        # 또는 go install github.com/zitrocy/gcrun@latest
```

> macOS(Apple Silicon)에서는 `cp`로 바이너리를 복사하면 코드서명이 깨져
> 커널이 SIGKILL(exit 137)합니다. `go build -o <대상경로>`로 직접 빌드하세요.

## 실행

```sh
gcrun                 # gcloud 활성 프로젝트 사용
gcrun -p my-project   # 프로젝트 지정
gcrun --version
```

## CLI

| 명령 | 하는 일 |
|------|---------|
| `gcrun` | 서비스·리비전·로그·메트릭을 TUI로 |
| `gcrun canary -s api` | 트래픽 10% → 30% → 100%, 단계마다 5xx/p95를 확인하고 기준을 넘으면 마지막 안정 리비전으로 자동 롤백 |
| `gcrun watch -s api` | 5xx·인스턴스 급증·Ready 이탈을 감시하고 Slack/Discord/JSON 웹훅으로 알림 (쿨다운 중복 제거) |
| `gcrun advisor -s api --export md` | 진단 리포트를 Markdown/JSON으로 저장 (`--all`이면 프로젝트 전체) |

```sh
gcrun canary -s api --dry-run                       # 계획만 출력
gcrun canary -s api --steps 5,25,100 --interval 90s --max-error-rate 2
gcrun watch -s api --slack-url https://hooks.slack.com/...
gcrun watch -s api --once --json --fail-on-alert    # 크론용
gcrun advisor -s api --export md -o report.md
```

## 키

| 화면 | 키 | 동작 |
|------|----|------|
| 전역 | `?` `q` `Esc` `r` | 도움말 / 종료 / 뒤로 / 새로고침 |
| 목록 | `Enter` `L` `y` `o` `/` | 상세 / 로그 / YAML / 브라우저 / 필터 |
| 상세 | `v` `L` `y` `t` | 리비전 / 로그 / YAML / 트래픽 → 최신 |
| 리비전 | `R` | 선택 리비전으로 트래픽 이동 (확인 후) |
| 로그 | `f` `s` `/` `w` `T` `c` | tail / 심각도 / 검색 / 줄바꿈 / 타임스탬프 / 초기화 |
| 셸 | `b` `p` `S` | bastion(IAP SSH) / 프록시 / 컨텍스트 셸 |
| VPC | `Enter` `a` | 선택 인스턴스로 IAP SSH / 터미널 토폴로지 애니메이션 |

## Chrome 사이드패널 (Pro)

별도로 판매하는 비공개 제품입니다. Cloud Run 콘솔 옆에 붙는 MV3 사이드패널이고,
로컬 브릿지(`gcrun serve`)가 `127.0.0.1`에서 `gcloud`를 대신 실행합니다.

| 기능 |
|------|
| 브릿지 상태와 콘솔 URL에서 읽은 프로젝트/리전/서비스 |
| 현재 리비전·트래픽 분배·Ready 상태·이미지 요약 |
| 화면에 있는 서비스의 CLI 명령 복사 |
| 원클릭 카나리 (단계·기준·드라이런·단계별 로그) |
| 원클릭 롤백 (리비전 선택 → 트래픽 100%) |
| 5xx / p95 / 인스턴스 실시간 감시 패널 |
| 멀티 프로젝트·멀티 리전 Fleet 점검 |
| Advisor / Fleet 리포트 내보내기 (md, json) |

- Chrome 웹스토어: <https://chromewebstore.google.com/detail/mobcbebnjeigolmbdalkbbipdibpilpo>
- 제품 소개와 Pro 빌드: <https://zitrocy.github.io/gcrun-releases/>

아무것도 수집하지 않습니다. 모든 요청은 `127.0.0.1`로만 가고, GCP 자격증명은
CLI가 쓰는 `gcloud` 로그인에 그대로 있습니다.

## 구조

```
main.go                  버전, 서브커맨드 디스패치, TUI 부트스트랩
internal/cli/            canary, watch, advisor
internal/canary/         트래픽 단계·기준·자동 롤백
internal/watch/          규칙 평가·쿨다운·Slack/Discord/웹훅 알림
internal/advisor/        진단 + Markdown/JSON 리포트 (TUI와 공유)
internal/gcloud/         gcloud 래퍼 + Knative JSON 파싱 (net, lb, monitoring, jobs, write, health)
internal/ui/             Bubble Tea 모델, 화면별 파일 하나
```

트래픽을 움직이는 동작(롤백·트래픽 분배·카나리 단계)은 항상 실행할 `gcloud` 명령을
보여주는 확인 다이얼로그를 거칩니다.

## 테스트

```sh
go test ./...                      # 7개 패키지, 네트워크·테스트 프로젝트 불필요
```

테스트는 `gcloud`를 스텁으로 대체하므로 구글에 요청하지 않습니다.

## 설정

마지막 프로젝트·리전·임퍼스네이트 계정·모니터링 범위를 OS 설정 디렉터리
(`$XDG_CONFIG_HOME` 또는 macOS `~/Library/Application Support`)에 저장해 다음 실행 때
복원합니다. 자격증명은 저장하지 않습니다 — 인증은 `gcloud`가 소유합니다.

| 환경 변수 | 용도 |
|-----------|------|
| `GCRUN_SLACK_WEBHOOK` / `GCRUN_DISCORD_WEBHOOK` / `GCRUN_WEBHOOK_URL` | `watch` 기본 웹훅 |

## 기여

이슈와 PR을 환영합니다 — [CONTRIBUTING.md](CONTRIBUTING.md)를 보세요.
자격증명이나 파괴적인 쓰기를 건드리는 변경이면 [SECURITY.md](SECURITY.md)를 먼저 읽어 주세요.

## 라이선스

MIT — [LICENSE](LICENSE). 함께 쓰는 Go 의존성은 각자의 라이선스를 따릅니다
(Bubble Tea, Bubbles, Lip Gloss 등은 MIT/BSD).
