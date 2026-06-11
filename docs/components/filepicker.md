# Filepicker Component

Package: `internal/tui/filepicker`

`filepicker.Model` is a thin wrapper over `charm.land/bubbles/v2/filepicker`
that presents a unified component supporting two interaction modes: file
selection (for upload) and directory selection (for multi-object save). It
owns its state, Update, View, and SetSize, and reports a typed `Result` to the
caller following the component intent pattern.

## Modes

| Mode | `ModeFile` | `ModeDir` |
|------|-----------|-----------|
| Use case | Pick an existing file (e.g. S3 upload) | Pick a directory (e.g. multi-object export destination) |
| Selectable | Regular files | Directories |
| Traversable | Both (navigation only for dirs) | Both (files visible for orientation) |

## Result Type

```go
type Result struct {
    Path      string // absolute path; empty until done
    Cancelled bool   // true when operator pressed cancel
    Done      bool   // check this first; true when Path set or Cancelled
}
```

`Result().Done` transitions from false to true exactly once per interaction
(on selection or cancel). Callers must not assume a specific Update call
produces the transition — check `Done` after every Update.

## Responsibilities

- Navigate filesystem directories (driven by bubbles filepicker).
- Report a typed `Result` when the operator selects a file/directory or
  cancels (esc at the filesystem root).
- Propagate size via `SetSize(w, h)`.
- Expose `Init()` to trigger the initial directory read.
- Expose `HighlightedPath()` for live path hints in the parent view.
- Expose `CurrentDirectory()` for breadcrumb display.

## Caller Responsibilities

Callers own:

- The modal chrome (title, border, help hints).
- Acting on the result when `Done` is true (open the upload flow, start the
  save export, or dismiss the overlay on cancel).
- Calling `Init()` when the picker first becomes visible and forwarding its
  returned `tea.Cmd`.
- Calling `SetSize(w, h)` on resize.
- NOT using the picker for constructing paths, validating permissions, or
  any AWS work.

## Cancel Semantics

The inner bubbles filepicker maps esc/back to "navigate up one directory."
`filepicker.Model` intercepts the back key at the wrapper level: when the
current directory has no parent (filesystem root), back is re-interpreted as
cancel. Operators at any non-root directory navigate up normally; pressing back
at root cancels.

## Example Usage

```go
// Open a file picker for upload:
picker := filepicker.New("", filepicker.ModeFile)
picker.SetSize(w, h)
cmd = picker.Init()

// In Update:
cmd = picker.Update(msg)
if r := picker.Result(); r.Done {
    if r.Cancelled {
        // dismiss overlay
    } else {
        // start upload with r.Path
    }
}
```

## Tests

`internal/tui/filepicker/filepicker_test.go` covers:

- ModeFile and ModeDir construction (FileAllowed / DirAllowed flags).
- SetSize flows to inner picker.
- Result starts as not Done.
- Cancel at filesystem root sets Cancelled+Done.
- Navigation from a sub-directory (esc) does not cancel.
- File selection sets Path+Done.
- View renders file names distinctively.
- CurrentDirectory and Mode accessors.
- Default start-dir fallback (no panic with empty startDir).
- KeyMap.Back includes esc (guard against upstream drift breaking cancel
  detection).
