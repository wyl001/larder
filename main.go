package main

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"github.com/wyl001/larder/internal/domain"
	"github.com/wyl001/larder/internal/platform"
	"github.com/wyl001/larder/internal/service"
	"github.com/wyl001/larder/internal/store"
	appui "github.com/wyl001/larder/internal/ui"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// quickShortcut summons the quick-capture window. The same keys are offered
// by the main window's button, so a keyboard another app already holds does
// not leave the feature unreachable.
const quickShortcut = "CmdOrCtrl+Shift+Space"

// searchShortcut summons the independent search window. It is distinct from
// the in-window search key (CmdOrCtrl+F) and from quick capture, so neither
// feature takes the other's keyboard.
const searchShortcut = "CmdOrCtrl+Shift+F"

func main() {
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	app := &appui.App{}
	quick := appui.NewQuick(nil)
	quickSearch := appui.NewQuickSearch(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// opened carries the store the background initialisation opened, or nil
	// when it failed, so OnQuit waits for it and reads it through the channel
	// instead of a variable the worker writes and the main thread reads.
	var opened chan *store.Store
	var database *store.Store // Set on the main thread once opened delivers.
	var window *mygo.Window
	var quickWindow *mygo.Window
	var searchWindow *mygo.Window
	var tray *mygo.Tray
	// quitting separates a real exit (tray menu, Cmd+Q, session end) from a
	// user closing the window, which only hides it.
	var quitting bool

	showMain := func() {
		if window == nil || window.IsDestroyed() {
			return
		}
		window.Restore()
		window.Show()
		window.Focus()
	}
	showQuick := func() {
		if quickWindow == nil || quickWindow.IsDestroyed() {
			return
		}
		quick.Open()
		quickWindow.Show()
		quickWindow.Focus()
	}
	showSearch := func() {
		if searchWindow == nil || searchWindow.IsDestroyed() {
			return
		}
		quickSearch.Open()
		searchWindow.Show()
		searchWindow.Focus()
	}

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		showMain()
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		// From here on a window close comes from the quit, not from the user.
		quitting = true
	})
	mygo.App.OnQuitCanceled(func() {
		// Something refused the quit: the app keeps running, so closing the
		// main window must go back to hiding it rather than exiting.
		quitting = false
	})
	mygo.App.OnQuit(func() {
		// The quit cannot be cancelled anymore: stop work, hand back the
		// shortcut and close the library before the process ends.
		cancel()
		if opened != nil {
			// The worker hands the store over before finishing, so a quit
			// waits for the hand-off rather than read a variable it may still
			// be writing. The wait is bounded: a store that cannot finish
			// opening (a slow disk, a held lock) must not keep ⌘Q hanging.
			select {
			case store, ok := <-opened:
				if ok && store != nil {
					database = store
				}
			case <-time.After(2 * time.Second):
				log.Printf("等待收藏库关闭超时，继续退出")
			}
		}
		if mygo.GlobalShortcut.IsRegistered(quickShortcut) {
			mygo.GlobalShortcut.Unregister(quickShortcut)
		}
		if mygo.GlobalShortcut.IsRegistered(searchShortcut) {
			mygo.GlobalShortcut.Unregister(searchShortcut)
		}
		if database != nil {
			if err := database.Close(); err != nil {
				log.Printf("关闭收藏库失败：%v", err)
			}
		}
		if tray != nil {
			tray.Destroy()
		}
	})
	mygo.App.OnWindowAllClosed(func() {
		// Closing the main window leaves the app in the background with its
		// shortcut and tray icon; quitting is the explicit exit above. The
		// listener exists only so the framework does not quit when the last
		// window closes.
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			showMain()
		}
	})
	mygo.App.WhenReady(func() {
		app.Context = ctx
		window = mygo.NewWindow(mygo.WindowOptions{
			Title:     "Larder",
			Width:     1280,
			Height:    860,
			MinWidth:  1000,
			MinHeight: 620,
			// Opens where the user left it last time.
			StateKey: "main",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(app.View),
		})
		window.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			// The close hides the window: its selection, filters and scroll
			// position stay for the next time the user brings it back.
			e.PreventDefault()
			window.Hide()
		})
		app.Publish = window.Update
		app.Live = func() bool { return !window.IsDestroyed() }
		app.Choose = func(kind domain.Type) (string, error) {
			if path, ok := stubPick(string(kind)); ok {
				return path, nil
			}
			return platform.ChooseLocal(window, kind)
		}
		app.ChooseBackup = func() (string, error) {
			if path, ok := stubPick("backup"); ok {
				return path, nil
			}
			return platform.ChooseBackup(window)
		}
		app.ChooseSave = func(suggested string) (string, error) {
			if path, ok := stubSave(suggested); ok {
				return path, nil
			}
			return platform.ChooseSavePath(window, suggested)
		}
		app.ChooseImport = func(kind string) (string, error) {
			if path, ok := stubPick(kind); ok {
				return path, nil
			}
			return platform.ChooseImport(window, kind)
		}
		app.OpenQuick = showQuick
		app.Quick = quick
		app.OpenSearch = showSearch
		app.QuickSearch = quickSearch

		quick.Context = ctx
		quick.Publish = func(fn func()) {
			if quickWindow != nil && !quickWindow.IsDestroyed() {
				quickWindow.Update(fn)
			}
		}
		quick.Live = func() bool { return quickWindow != nil && !quickWindow.IsDestroyed() }
		quick.Hide = func() {
			if quickWindow != nil && !quickWindow.IsDestroyed() {
				quickWindow.Hide()
			}
		}
		quick.Choose = func(kind domain.Type) (string, error) {
			return platform.ChooseLocal(quickWindow, kind)
		}
		quick.ReadClipboard = mygo.Clipboard.ReadText
		quick.OnSaved = func(message string) {
			// The two windows share one library: a save in the quick window
			// must show up in the main window's list and navigation, and the
			// quick window hides itself, so the notice is shown here where it
			// stays visible. During a quit the app is no longer alive, and
			// starting a read against a store that is closing would only fail.
			if !app.Ready || !app.Alive() {
				return
			}
			app.Notice.Set(message)
			app.Reload()
		}
		quickWindow = mygo.NewWindow(mygo.WindowOptions{
			Title:           "快速收藏",
			Width:           560,
			Height:          620,
			MinWidth:        480,
			MinHeight:       560,
			Hidden:          true,
			AlwaysOnTop:     true,
			StateKey:        "quick",
			DisableMinimize: true,
			Content:         ui.View(quick.View),
		})
		quickWindow.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			// The draft stays: the shortcut brings it back as it was left.
			e.PreventDefault()
			quickWindow.Hide()
		})

		quickSearch.Context = ctx
		quickSearch.Publish = func(fn func()) {
			if searchWindow != nil && !searchWindow.IsDestroyed() {
				searchWindow.Update(fn)
			}
		}
		quickSearch.Live = func() bool { return searchWindow != nil && !searchWindow.IsDestroyed() }
		quickSearch.Hide = func() {
			if searchWindow != nil && !searchWindow.IsDestroyed() {
				searchWindow.Hide()
			}
		}
		quickSearch.OnOpened = func(id, message string) {
			// Opening from the search window records the visit in the shared
			// library; the main window reads again so its list, "最近访问"
			// view and detail describe what just happened.
			if !app.Ready || !app.Alive() {
				return
			}
			app.Notice.Set(message)
			app.SelectResource(id)
			app.Reload()
		}
		searchWindow = mygo.NewWindow(mygo.WindowOptions{
			Title:           "快速搜索",
			Width:           640,
			Height:          560,
			MinWidth:        480,
			MinHeight:       360,
			Hidden:          true,
			AlwaysOnTop:     true,
			StateKey:        "search",
			DisableMinimize: true,
			Content:         ui.View(quickSearch.View),
		})
		searchWindow.OnClose(func(e *mygo.CloseEvent) {
			if quitting {
				return
			}
			// The keyword stays, so the shortcut brings the window back as
			// the user left it.
			e.PreventDefault()
			searchWindow.Hide()
		})

		menu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开 Larder", Click: func(*mygo.MenuItem, *mygo.Window) { showMain() }},
			{Label: "快速收藏", Click: func(*mygo.MenuItem, *mygo.Window) { showQuick() }},
			{Label: "快速搜索", Click: func(*mygo.MenuItem, *mygo.Window) { showSearch() }},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		})
		var trayErr error
		tray, trayErr = mygo.NewTray(mygo.TrayOptions{
			ID:             "larder",
			Icon:           platform.TrayIcon(),
			IconIsTemplate: true,
			ToolTip:        "Larder",
			Menu:           menu,
		})
		if trayErr != nil {
			log.Printf("创建托盘图标失败：%v", trayErr)
			app.TrayError.Set(trayErr)
			tray = nil
		}
		if err := mygo.GlobalShortcut.Register(quickShortcut, showQuick); err != nil {
			log.Printf("注册快捷键失败：%v", err)
			app.ShortcutError.Set(err)
		}
		if err := mygo.GlobalShortcut.Register(searchShortcut, showSearch); err != nil {
			log.Printf("注册搜索快捷键失败：%v", err)
			app.SearchShortcutError.Set(err)
		}
		opened = make(chan *store.Store, 1)
		go func() {
			dir, err := mygo.App.Path(mygo.PathUserData)
			var database *store.Store
			var recovery string
			prefsPath := ""
			if err == nil {
				prefsPath = filepath.Join(dir, "ui-state.json")
				library := filepath.Join(dir, "larder.db")
				// A restore that was interrupted last time is settled before
				// the library is opened: otherwise this launch would open
				// whatever file the swap left behind, or create an empty one
				// over data that is waiting to be put back.
				if store.PendingRestore(library) {
					recovery, err = store.RecoverInterruptedRestore(library)
				}
			}
			if err == nil {
				database, err = store.Open(ctx, filepath.Join(dir, "larder.db"))
			}
			library := (*service.Library)(nil)
			if err == nil {
				library = service.New(database)
			}
			// Hand the store over before any result is published, so a quit
			// that is waiting sees it whichever finishes first.
			opened <- database
			close(opened)
			app.Post(func() {
				if !app.Alive() {
					return
				}
				app.LoadError = err
				app.Ready = err == nil
				if app.Ready {
					app.Library = library
					quick.Library = library
					quickSearch.Library = library
					app.LoadUIPreferences(prefsPath)
					app.Query = appui.DefaultQuery()
					if recovery != "" {
						app.Notice.Set(recovery)
					}
					app.Reload()
					app.BackfillSearchText()
				}
			})
		}()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(fmt.Errorf("启动失败：%w", err))
	}
}
