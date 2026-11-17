package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type helpEntry struct{ key, desc string }
type helpGroup struct {
	title   string
	intro   string // optional paragraph shown under the title
	entries []helpEntry
}

// helpGroups is the full reference shown by '?'. gcon's help is sparse — this
// is intentionally exhaustive, grouped by context, and explains *why* (e.g. the
// Cloud Run no-exec caveat) rather than just listing keys.
var helpGroups = []helpGroup{
	{title: "전역", entries: []helpEntry{
		{"?", "이 도움말 열기/닫기 · ↑↓로 스크롤"},
		{"q  /  Ctrl+C", "프로그램 종료. Esc로는 절대 종료되지 않습니다."},
		{"Esc", "한 단계 뒤로. 서비스 목록 최상위에서는 활성 필터만 해제합니다."},
		{"r", "현재 화면 데이터 새로고침 (gcloud 재조회)."},
	}},
	{title: "이동 (목록 · 뷰포트 공통)", entries: []helpEntry{
		{"↑ / k", "한 줄 위로"},
		{"↓ / j", "한 줄 아래로"},
		{"g / Home", "맨 위로 점프"},
		{"G / End", "맨 아래로 점프"},
		{"PgUp / Ctrl+U", "한 페이지 위로"},
		{"PgDn / Ctrl+D", "한 페이지 아래로"},
		{"마우스 휠", "스크롤 (마우스 지원 터미널)"},
	}},
	{title: "서비스 목록", entries: []helpEntry{
		{"1/2/3 · Tab", "섹션 포커스: 1 리소스(리스트) · 2 모니터 · 3 로그 (Cmd+숫자는 터미널이 가로채서 안 됨)"},
		{"Enter", "선택 서비스 상세 보기"},
		{"l", "로그 뷰어 (실시간 tail)"},
		{"m", "모니터링 대시보드 (메트릭)"},
		{"y", "YAML(describe) 보기"},
		{"o", "서비스 URL을 기본 브라우저로 열기"},
		{"b", "bastion 타고 VPC 진입 (아래 '셸 / 접속' 참고)"},
		{"p", "인증 프록시 시작"},
		{"S", "컨텍스트 셸 진입"},
		{"x", "컨텍스트 전환 (프로파일·프로젝트·리전)"},
		{"J", "Cloud Run Jobs 목록 (또는 : 팔레트에서 jobs)"},
		{"/", "이름으로 실시간 필터. 입력하면서 좁혀지고, Enter 확정 · Esc 취소."},
	}},
	{title: "서비스 상세", intro: "개요 · 스케일링 · 컨테이너 · 환경변수 · 트래픽 분할을 한 화면에서 봅니다.", entries: []helpEntry{
		{"v", "리비전 목록으로 이동"},
		{"l", "로그 뷰어 열기"},
		{"m", "모니터링 대시보드"},
		{"n", "네트워크 토폴로지 / 연결성"},
		{"y", "YAML 보기"},
		{"b / p / S", "bastion 진입 / 프록시 / 컨텍스트 셸"},
		{"t", "트래픽 100%를 최신 리비전으로 이동 (확인 후 실행)"},
		{"s", "스케일 변경 (min,max) — 확인 다이얼로그에 gcloud 명령 표시 후 y로만 실행"},
		{"e", "환경변수 추가/수정 (KEY=VALUE) — 새 리비전 배포"},
		{"i", "이미지 교체 = 재배포 (전체 이미지 경로) — 새 리비전"},
		{"o", "URL 브라우저로 열기"},
	}},
	{title: "리비전", intro: "트래픽 비중과 준비 상태를 리비전별로 봅니다.", entries: []helpEntry{
		{"R", "선택 리비전으로 롤백 — 트래픽 100% 이동 (확인 후 실행)"},
		{"Esc", "상세로 돌아가기"},
	}},
	{title: "로그 뷰어", intro: "Cloud Logging을 3초 주기로 폴링해 tail합니다. 색상은 심각도 기준.", entries: []helpEntry{
		{"f", "실시간 tail 켜기/끄기. 끄면 스크롤이 고정됩니다."},
		{"s", "심각도 필터 순환: ALL → INFO+ → WARN+ → ERROR+ (해당 레벨 이상만)"},
		{"/", "텍스트 검색. 입력 중 실시간으로 일치 항목만 남고 하이라이트됩니다."},
		{"w", "긴 줄 줄바꿈(wrap) 토글"},
		{"T", "타임스탬프(로컬 시간) 표시 토글"},
		{"c", "현재 버퍼 비우기 (화면 클리어, 이후 tail은 계속)"},
		{"r", "최근 1시간치를 처음부터 다시 로드"},
		{"Esc", "이전 화면으로 (tail 중지)"},
	}},
	{title: "셸 / 접속  ⚠ Cloud Run은 live 인스턴스 exec이 없습니다", intro: "ECS exec·kubectl exec처럼 '돌아가는 인스턴스'에 붙는 건 불가능합니다. internal 인그레스 서비스는 VPC 밖에서 안 닿으므로 bastion을 타고 들어가야 합니다.", entries: []helpEntry{
		{"b  bastion 진입", "서비스가 속한 VPC의 GCE 인스턴스를 골라 IAP 터널로 SSH 진입. 내부에서 internal URL을 curl하거나 DB 등 사설 리소스에 접근. internal 인그레스 서비스의 정석 접근법."},
		{"p  프록시", "gcloud run services proxy. 인증 로컬 프록시로 localhost 호출. 단 internal 인그레스 서비스는 VPC 밖이라 보통 실패 — public 서비스용."},
		{"S  컨텍스트 셸", "로컬 $SHELL로 빠져나가되 $GCRUN_SERVICE/REGION/PROJECT/URL 변수와 gcloud 치트시트를 깔아줍니다. 인스턴스 접속이 아니라 'gcloud 칠 때 편하라고'. exit로 복귀."},
	}},
	{title: "VPC 접속 (bastion 목록)", intro: "b 키로 진입. 서비스의 VPC에 속한 인스턴스를 보여줍니다. 진입 시 그 서비스의 내부 LB Host/IP를 자동 탐색해, SSH 배너에 바로 쓸 curl 명령을 박아줍니다.", entries: []helpEntry{
		{"1-9", "번호로 바로 그 인스턴스에 IAP SSH 접속"},
		{"Enter", "커서로 선택한 인스턴스에 IAP SSH 진입 (외부 IP 없어도 OK). exit/Ctrl+D로 복귀"},
		{"i", "이미지 셸 — 그 bastion에서 서비스 이미지를 docker run으로 띄워 셸 진입 (같은 컨테이너 환경, in-VPC). docker+AR pull 권한 필요"},
		{"r", "인스턴스 목록 새로고침"},
		{"Esc", "이전 화면으로"},
	}},
	{title: "컨텍스트 전환 (x)", intro: "gcloud 프로파일·프로젝트·리전을 TUI 안에서 바꿉니다. 적용하면 즉시 그 컨텍스트로 서비스 목록을 다시 불러옵니다.", entries: []helpEntry{
		{"x", "컨텍스트 전환 화면 열기"},
		{"Tab / 1 2 3", "프로파일 ↔ 프로젝트 ↔ 리전 모드 전환"},
		{"Enter", "선택 적용 (프로파일 activate / 프로젝트 set / 리전 필터)"},
		{"/", "프로젝트 모드에서 이름·ID 필터"},
		{"Esc", "닫기"},
	}},
	{title: "모니터링 (m)", intro: "Cloud Monitoring 메트릭을 스파크라인으로. 요청률·에러율·지연(p50/p95/p99)·인스턴스 수·CPU/메모리.", entries: []helpEntry{
		{"m", "선택 서비스의 모니터링 대시보드 열기"},
		{"W", "시간 범위 순환: 30분 → 1시간 → 3시간 → 6시간"},
		{"a", "자동 새로고침(30초) 켜기/끄기"},
		{"r", "지금 즉시 다시 조회"},
		{"Esc", "이전 화면으로"},
	}},
	{title: "네트워크 / 연결성 (n)", intro: "서비스 기준 VPC 토폴로지(당신→bastion→내부LB→서비스→DB/Redis/Kafka/ELK)와 연결성 테스트.", entries: []helpEntry{
		{"n", "네트워크 토폴로지 + 연결성 화면 열기"},
		{"a", "터미널 애니메이션 토폴로지 — 요청 점이 흐르는 뷰(빨강=5xx). gcrun 안에서 바로"},
		{"w", "웹 토폴로지 — gcrun 내장 서버를 띄워 브라우저에 APM식 애니메이션 토폴로지(실시간)를 엶"},
		{"↑↓ / 1-9", "백엔드(DB/Redis/Kafka/ELK)에 bastion 경유 접속 — 추천 클라이언트 명령이 깔린 셸로 진입"},
		{"(자동)", "내 노트북에서 run.app DNS/TCP/HTTP 검사 — internal이면 차단되는 게 정상"},
		{"t", "bastion 경유로 내부 LB·백엔드까지 실제 도달 검사 (IAP SSH 1회로 일괄)"},
		{"r", "토폴로지 새로고침"},
		{"Esc", "이전 화면으로"},
	}},
	{title: "Cloud Run Jobs (J)", intro: "서비스와 별개인 Jobs. 목록에서 Enter로 실행 이력, e로 지금 실행(확인 후).", entries: []helpEntry{
		{"J", "Jobs 목록 열기 (서비스 목록에서)"},
		{"Enter", "선택 잡의 실행 이력(executions) 보기"},
		{"e", "잡 지금 실행 (확인 다이얼로그 후 gcloud run jobs execute)"},
		{"r / Esc", "새로고침 / 뒤로"},
	}},
	{title: "명령 팔레트 ( : )", intro: "어디서든 ':'로 열어 서비스 점프 또는 명령 실행. 입력하면 서비스/명령이 실시간 필터됨.", entries: []helpEntry{
		{":", "팔레트 열기"},
		{"서비스명 입력", "그 서비스 상세로 점프"},
		{"logs/monitor/network/bastion/yaml/context", "현재 서비스에 해당 동작"},
		{"복사: URL / curl / 이미지 / env", "클립보드로 복사 (pbcopy)"},
		{"↑↓ · Enter · Esc", "이동 · 실행 · 닫기"},
	}},
	{title: "설정 저장", intro: "마지막 프로젝트·리전·impersonate·모니터링 범위를 ~/.config(또는 ~/Library/Application Support)/gcrun/state.json 에 저장해 다음 실행 때 복원. -p 플래그가 있으면 그게 우선.", entries: nil},
	{title: "확인 다이얼로그", entries: []helpEntry{
		{"y / Enter", "실행"},
		{"n / Esc", "취소"},
	}},
}

// buildHelpContent renders the scrollable body of the help overlay.
func buildHelpContent(width int) string {
	var b strings.Builder
	keyW := 14
	for i, g := range helpGroups {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(helpSectionStyle.Render(g.title) + "\n")
		if g.intro != "" {
			b.WriteString(helpDescStyle.Render(wrapText(g.intro, width)) + "\n")
		}
		for _, e := range g.entries {
			k := helpKeyStyle.Render(padRight(e.key, keyW))
			indent := keyW + 2
			desc := e.desc
			// wrap long descriptions, indenting continuation under the description column
			if lipgloss.Width(k+desc) > width {
				desc = wrapIndent(desc, width-indent, indent)
			}
			b.WriteString("  " + k + helpDescStyle.Render(desc) + "\n")
		}
	}
	return b.String()
}

func (m *Model) openHelp() {
	m.showHelp = true
	m.helpVP.SetContent(buildHelpContent(m.helpVP.Width))
	m.helpVP.GotoTop()
}

func (m Model) helpView() string {
	title := helpTitleStyle.Render("gcrun — Cloud Run TUI  ·  도움말")
	sub := helpDescStyle.Render("gcloud 인증을 그대로 사용 · 변경 작업은 모두 실행 전 확인")
	foot := helpDescStyle.Render("↑↓ 스크롤  ·  ? / Esc / q 로 닫기")
	body := title + "\n" + sub + "\n\n" + m.helpVP.View() + "\n\n" + foot
	box := helpBoxStyle.Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func padRight(s string, w int) string {
	if lipgloss.Width(s) >= w {
		return s + "  "
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

// wrapIndent wraps text to width and indents continuation lines by `indent` spaces.
func wrapIndent(s string, width, indent int) string {
	if width < 10 {
		width = 10
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
		} else if lipgloss.Width(cur+" "+w) > width {
			lines = append(lines, cur)
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	pad := strings.Repeat(" ", indent)
	for i := 1; i < len(lines); i++ {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m Model) dialogOverlay(bg string) string {
	if m.dlg == nil {
		return bg
	}
	maxw := clampInt(m.width-12, 30, 90)
	var wrapped []string
	for _, ln := range strings.Split(m.dlg.prompt, "\n") {
		wrapped = append(wrapped, wrapText(ln, maxw))
	}
	content := warnStyle.Render("⚠  확인") + "\n\n" +
		strings.Join(wrapped, "\n") + "\n\n" +
		helpKeyStyle.Render("y/Enter") + helpDescStyle.Render(" 실행    ") +
		helpKeyStyle.Render("n/Esc") + helpDescStyle.Render(" 취소")
	box := dialogBoxStyle.MaxWidth(maxw + 8).Render(content)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}
