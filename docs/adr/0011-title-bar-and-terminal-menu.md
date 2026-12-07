# 0011. Hidden title bar; terminal-area right-click menu

Status: Accepted

## Context

The design has a custom title bar: brand and sidebar toggle on the left, the
search field and two icons in the toolbar. MyGo offers `TitleBarHidden`, which
gives the page the whole window and keeps the system's window controls on top.

## Decision

- The window is created with `TitleBarStyle: TitleBarHidden`. The brand row
  and the toolbar are the drag handles (`Element.DragWindow`) and keep clear of
  the controls using `Context.TitleBar()`: the toolbar reserves `Right`, and
  the sidebar moves its brand below `Bottom` when controls occupy `Left`.
  This covers macOS traffic lights and Linux decorations configured on either
  side; Windows caption buttons are on the right. The real-window behavior
  still needs verification on native Windows and macOS.
- The terminal's right-click menu stays MyGo's own (Copy, Paste, Select All,
  Clear). The terminal view does not let an application add items, and it has
  no public selection API, so replacing the menu would lose Copy. Search is
  `⌘F`. New tab and Duplicate tab live in the block header menu and the tab
  chip menu, as one entry each. The old "open the current directory in a new
  tab" label is not a separate item: that action is Duplicate tab.

## Consequences

The terminal-area menu stays MyGo's four items. New tab and Duplicate tab are
in the block and tab menus, which DESIGN §4.7 now describes. If MyGo adds menu
extension or a selection getter, extra terminal items would be a small change
in `internal/ui/menus.go`.
