# gcrun — Cloud Run TUI

GCP Cloud Run을 터미널에서 빠르게 둘러보는 TUI. `gcon`을 레퍼런스로 만들되,
세 가지 불편을 정면으로 고쳤습니다:

- **Esc로는 절대 종료되지 않습니다.** Esc는 항상 한 단계 뒤로만 갑니다.
  종료는 최상위에서 `q` 또는 `Ctrl+C`.
- **`?` 도움말이 충실합니다.** 화면별 키 전부를 그룹으로 정리.
- **전용 로그 뷰어.** 실시간 tail, 심각도 필터, 검색 하이라이트, 줄바꿈/타임스탬프 토글.

인증은 기존 `gcloud` 로그인을 그대로 사용합니다(`gcloud` CLI 필요).

## 요구 사항

- Go 1.26+
- Google Cloud CLI (`gcloud`) — Cloud Run 조회 권한이 있는 계정으로 로그인되어 있어야 함
- (선택) bastion 진입: `roles/iap.tunnelResourceAccessor`, OS Login 권한, IAP 방화벽(`35.235.240.0/20:22`)

## 빌드 / 설치

소스에서 직접 빌드:

```sh
gcloud auth login
gcloud config set project YOUR_PROJECT_ID

go build -o gcrun .      # 현재 디렉터리에 빌드
```

> ⚠ macOS(Apple Silicon)에서는 `cp`로 바이너리를 복사하면 코드서명이 깨져
> 커널이 SIGKILL(exit 137)합니다. `go build -o <대상경로>`로 **직접 빌드**하면
> ad-hoc 서명이 붙어 정상 실행됩니다.

소스가 공개되어 있지 않으므로 `go install` 대신, 미리 빌드된 바이너리를
[gcrun-releases](https://github.com/zitrocy/gcrun-releases/releases)에서 받아
설치합니다(OS·아키텍처별 파일과 `checksums.txt` 제공).

## 실행

```sh
gcrun                 # gcloud 활성 프로젝트 사용
gcrun -p my-project   # 프로젝트 지정
gcrun --version
gcrun serve           # TUI 대신 JSON API 서버 (127.0.0.1:8787)
gcrun serve --addr 0.0.0.0:8787 --origin http://localhost:3000
```

## 화면 흐름

```
Services (목록)
  ├─ Enter ─→ Detail (개요·스케일·컨테이너·env·트래픽)
  │            ├─ v ─→ Revisions (R로 롤백)
  │            ├─ L ─→ Logs
  │            ├─ y ─→ YAML
  │            └─ t ─→ 트래픽 100% 최신으로
  ├─ L ─→ Logs
  └─ y ─→ YAML
```

## 주요 키 (전체는 앱에서 `?` — 스크롤 가능)

| 화면 | 키 | 동작 |
|------|----|------|
| 전역 | `?` / `q` / `Esc` / `r` | 도움말 / 종료 / 뒤로 / 새로고침 |
| 목록 | `Enter` `L` `y` `o` `/` | 상세 / 로그 / YAML / 브라우저 / 필터 |
| 상세 | `v` `L` `y` `t` | 리비전 / 로그 / YAML / 트래픽→최신 |
| 리비전 | `R` | 선택 리비전으로 롤백 (확인 후) |
| 로그 | `f` `s` `/` `w` `T` `c` | tail / 심각도 / 검색 / 줄바꿈 / 시간 / 비우기 |
| 셸/접속 | `b` `p` `S` | bastion 진입 / 프록시 / 컨텍스트 셸 |
| VPC 접속 | `Enter` | 선택 인스턴스로 IAP SSH |

## 셸 / 접속 — Cloud Run의 현실

⚠ **Cloud Run은 실행 중인 인스턴스에 exec/SSH로 붙을 수 없습니다** (ECS exec·`kubectl exec`와 다름).
게다가 internal 인그레스 서비스는 VPC 밖에서 `*.run.app`에 닿지도 않습니다. 그래서:

- **`b` bastion 진입** (정석) — 서비스가 속한 VPC의 GCE 인스턴스를 골라 **IAP 터널 SSH**로 들어갑니다.
  외부 IP 없는 bastion도 `--tunnel-through-iap`로 진입. 내부에서 internal URL을 `curl`하거나 DB 등 사설 리소스 접근.
- **`p` 프록시** — `gcloud run services proxy`. 로컬 인증 프록시. 단 internal 인그레스 서비스는 보통 실패(public 서비스용).
- **`S` 컨텍스트 셸** — 로컬 `$SHELL`에 `$GCRUN_SERVICE/REGION/PROJECT/URL` + gcloud 치트시트를 깔아줍니다(인스턴스 접속 아님, gcloud 칠 때 편의용).

## 릴리즈

`v*` 태그를 푸시하면 GitHub Actions(`.github/workflows/release.yml`)가
4개 타깃(darwin·linux × arm64·amd64)을 크로스 빌드해 체크섬과 함께
[gcrun-releases](https://github.com/zitrocy/gcrun-releases)에 자동 발행합니다.
이 저장소는 소스 비공개, 릴리즈 저장소는 바이너리만 공개입니다.

## 구조

```
main.go                  플래그 파싱, 부트스트랩, `serve` 서브커맨드
internal/gcloud/         gcloud CLI 래퍼 + Knative JSON 파싱 (net·lb·monitoring·jobs·write)
internal/server/         JSON API + 토폴로지 대시보드 (localhost 전용)
internal/ui/             Bubble Tea 모델 (화면별 파일 분리)
```

변경 작업(롤백·트래픽 이동)은 모두 실행 전 확인 다이얼로그를 거칩니다.

## 설정 파일

`gcrun`은 마지막으로 쓴 프로젝트·리전·임퍼소네이트 계정·모니터링 창을
OS 설정 디렉터리(`$XDG_CONFIG_HOME` 또는 macOS `~/Library/Application Support`)에 저장합니다.
자격 증명은 저장하지 않습니다 — 인증은 전부 `gcloud`가 담당합니다.
