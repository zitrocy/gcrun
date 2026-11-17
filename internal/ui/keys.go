package ui

import "github.com/charmbracelet/bubbles/key"

// keyMap holds every binding in the app. Bindings are grouped so the help
// overlay can present them by context — addressing gcon's thin help.
type keyMap struct {
	// global
	Quit    key.Binding
	Help    key.Binding
	Back    key.Binding
	Refresh key.Binding

	// navigation
	Up    key.Binding
	Down  key.Binding
	Enter key.Binding
	Top   key.Binding
	Bottom key.Binding
	PageUp key.Binding
	PageDown key.Binding

	// list
	Filter key.Binding
	Logs   key.Binding
	YAML   key.Binding
	Open   key.Binding

	// detail
	Revisions key.Binding
	Rollback  key.Binding
	ToLatest  key.Binding

	// shell / connect
	Proxy    key.Binding
	Shell    key.Binding
	Bastion  key.Binding
	ImgShell key.Binding

	// monitoring
	Monitor key.Binding
	Window  key.Binding

	// context switching
	Context key.Binding

	// jobs
	Jobs    key.Binding
	Execute key.Binding

	// network
	Network key.Binding
	Probe   key.Binding
	Web     key.Binding
	Animate key.Binding

	// logs view
	Search    key.Binding
	NextMatch key.Binding
	PrevMatch key.Binding
	Follow    key.Binding
	Wrap      key.Binding
	Timestamps key.Binding
	SevFilter key.Binding
	Clear     key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Quit:    key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "종료")),
		Help:    key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "도움말")),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "뒤로")),
		Refresh: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "새로고침")),

		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "위로")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "아래로")),
		Enter:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "선택/상세")),
		Top:      key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "맨 위")),
		Bottom:   key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "맨 아래")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("PgUp", "페이지 위")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("PgDn", "페이지 아래")),

		Filter: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "필터")),
		Logs:   key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "로그")),
		YAML:   key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "YAML 보기")),
		Open:   key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "브라우저 열기")),

		Revisions: key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "리비전 목록")),
		Rollback:  key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "이 리비전으로 롤백")),
		ToLatest:  key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "트래픽→최신")),

		Proxy:   key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "인증 프록시 (localhost)")),
		Shell:   key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "컨텍스트 셸 진입")),
		Bastion:  key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "bastion 타고 VPC 진입")),
		ImgShell: key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "bastion에서 이미지 셸 (docker run)")),

		Monitor: key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "모니터링 (메트릭)")),
		Window:  key.NewBinding(key.WithKeys("W"), key.WithHelp("W", "시간 범위 순환")),

		Context: key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "컨텍스트 전환 (프로파일·프로젝트·리전)")),

		Jobs:    key.NewBinding(key.WithKeys("J"), key.WithHelp("J", "Cloud Run Jobs")),
		Execute: key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "잡 지금 실행")),

		Network: key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "네트워크 토폴로지 / 연결성")),
		Probe:   key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "bastion 경유 연결성 테스트")),
		Web:     key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "웹 토폴로지 (브라우저)")),
		Animate: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "터미널 애니메이션 토폴로지")),

		Search:     key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "검색")),
		NextMatch:  key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "다음 일치")),
		PrevMatch:  key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "이전 일치")),
		Follow:     key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "실시간 tail on/off")),
		Wrap:       key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "줄바꿈 토글")),
		Timestamps: key.NewBinding(key.WithKeys("T"), key.WithHelp("T", "타임스탬프 토글")),
		SevFilter:  key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "심각도 필터 순환")),
		Clear:      key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "화면 비우기")),
	}
}
