//go:build windows

// Janela própria do gadget, com o painel dentro (WebView2).
// Assim não existe barra de título nem botões do Windows: a janela é só o
// painel, com cantos arredondados, fora da barra de tarefas e atrás das
// outras janelas.
package main

import (
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"
)

const classeGadget = "CarpaPainelGadget"

func init() { runtime.LockOSThread() } // a janela e o WebView2 vivem na thread principal

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	ole32               = syscall.NewLazyDLL("ole32.dll")
	pGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
	pCoInitializeEx     = ole32.NewProc("CoInitializeEx")
	pRegisterClassExW   = user32.NewProc("RegisterClassExW")
	pCreateWindowExW    = user32.NewProc("CreateWindowExW")
	pDefWindowProcW     = user32.NewProc("DefWindowProcW")
	pGetMessageW        = user32.NewProc("GetMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessageW   = user32.NewProc("DispatchMessageW")
	pPostQuitMessage    = user32.NewProc("PostQuitMessage")
	pLoadCursorW        = user32.NewProc("LoadCursorW")
	pDestroyWindow      = user32.NewProc("DestroyWindow")
	pCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	hwndGadget          uintptr
	navegador           *edge.Chromium
	procJanelaGadgetPtr = syscall.NewCallback(procJanelaGadget)
)

const (
	wmDestroy           = 0x0002
	wmMove              = 0x0003
	wmSize              = 0x0005
	wmWindowPosChanging = 0x0046
	wmEraseBkgnd        = 0x0014
	wsExNoActivate      = 0x08000000
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type windowPos struct {
	Hwnd            uintptr
	HwndInsertAfter uintptr
	X, Y, Cx, Cy    int32
	Flags           uint32
}

type msgW struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	Private uint32
}

func procJanelaGadget(h, m, wp, lp uintptr) uintptr {
	switch uint32(m) {
	case wmSize:
		if navegador != nil {
			navegador.Resize()
		}
	case wmMove:
		if navegador != nil {
			_ = navegador.NotifyParentWindowPositionChanged()
		}
	case wmWindowPosChanging:
		// gadget: fica sempre atrás das outras janelas, mesmo quando clicado
		p := (*windowPos)(unsafe.Pointer(lp))
		if p.Flags&swpNoZOrder == 0 {
			p.HwndInsertAfter = hwndBottom
		}
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

// O WebView2 (o mesmo motor do Edge) está instalado?
func temWebView2() bool {
	v, err := webviewloader.GetInstalledVersion()
	return err == nil && v != ""
}

// Cria a janela do gadget, coloca o painel dentro e fica rodando até ela fechar.
func rodarGadgetWebView(url string) bool {
	pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	inst, _, _ := pGetModuleHandleW.Call(0)
	nome, _ := syscall.UTF16PtrFromString(classeGadget)
	titulo, _ := syscall.UTF16PtrFromString(tituloJanela)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)     // IDC_ARROW
	fundo, _, _ := pCreateSolidBrush.Call(0x1E120A) // #0a121e (BGR)
	wc := wndClassEx{
		WndProc: procJanelaGadgetPtr, Instance: inst, Cursor: cursor,
		Background: fundo, ClassName: nome,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	h, _, _ := pCreateWindowExW.Call(
		wsExTool, uintptr(unsafe.Pointer(nome)), uintptr(unsafe.Pointer(titulo)),
		wsPopup|wsClipChild|wsClipSib,
		uintptr(gx), uintptr(gy), uintptr(gw), uintptr(gh),
		0, 0, inst, 0)
	if h == 0 {
		return false
	}
	hwndGadget = h
	arredondar(h, gw, gh)
	pShowWindow.Call(h, swShowNoActivate)
	pSetWindowPos.Call(h, hwndBottom, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)

	navegador = edge.NewChromium()
	navegador.DataPath = filepath.Join(os.Getenv("LOCALAPPDATA"), `CarpaPainel\webview2`)
	if !navegador.Embed(h) {
		pDestroyWindow.Call(h)
		hwndGadget = 0
		navegador = nil
		return false
	}
	if s, err := navegador.GetSettings(); err == nil {
		_ = s.PutAreDefaultContextMenusEnabled(false)
		_ = s.PutIsStatusBarEnabled(false)
		_ = s.PutAreDevToolsEnabled(false)
		_ = s.PutIsZoomControlEnabled(false)
		_ = s.PutIsPinchZoomEnabled(false)
		_ = s.PutIsSwipeNavigationEnabled(false)
		_ = s.PutAreBrowserAcceleratorKeysEnabled(false)
	}
	navegador.Resize()
	navegador.Navigate(url)

	var m msgW
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	hwndGadget = 0
	return true
}
