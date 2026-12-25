package pathroot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const fileRenameInformationEx = 65

type renameInformation struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
	FileName       [windows.MAX_PATH]uint16
}

// RenameAcross moves a, a name in the open folder src, to the name b in the
// open folder dst. The two folders need no common root. It follows no link in
// a or b.
func RenameAcross(src *os.Root, a string, dst *os.Root, b string) error {
	if err := renameAcross(src, a, dst, b); err != nil {
		return &os.LinkError{Op: "rename", Old: filepath.Join(src.Name(), a), New: filepath.Join(dst.Name(), b), Err: err}
	}
	return nil
}

func renameAcross(src *os.Root, a string, dst *os.Root, b string) error {
	a, err := plainName(a)
	if err != nil {
		return err
	}
	if b, err = plainName(b); err != nil {
		return err
	}
	if li, err := dst.Lstat(b); err == nil && li.IsDir() {
		if from, err := src.Lstat(a); err != nil {
			return err
		} else if !os.SameFile(from, li) {
			return syscall.EEXIST
		}
	}
	sf, err := src.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = sf.Close() }()
	df, err := dst.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = df.Close() }()

	name, err := windows.NewNTUnicodeString(a)
	if err != nil {
		return err
	}
	attrs := &windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(sf.Fd()), ObjectName: name, Attributes: windows.OBJ_CASE_INSENSITIVE}
	attrs.Length = uint32(unsafe.Sizeof(*attrs))
	var h windows.Handle
	err = windows.NtCreateFile(&h, windows.SYNCHRONIZE|windows.DELETE, attrs, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return dosError(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()

	to, err := windows.UTF16FromString(b)
	if err != nil {
		return err
	}
	info := renameInformation{RootDirectory: windows.Handle(df.Fd())}
	if len(to) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	info.FileNameLength = uint32(copy(info.FileName[:], to)-1) * 2
	set := func(flags, class uint32) error {
		info.Flags = flags
		return windows.NtSetInformationFile(h, &windows.IO_STATUS_BLOCK{}, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), class)
	}
	if set(windows.FILE_RENAME_REPLACE_IF_EXISTS|windows.FILE_RENAME_POSIX_SEMANTICS, fileRenameInformationEx) == nil {
		return nil
	}
	return dosError(set(windows.FILE_RENAME_REPLACE_IF_EXISTS, windows.FileRenameInformation))
}

func plainName(name string) (string, error) {
	const top = `C:\`
	p, err := windows.FullPath(top + name)
	if err != nil {
		return "", err
	}
	base, ok := strings.CutPrefix(p, top)
	if !ok || strings.Contains(base, `\`) || !filepath.IsLocal(base) {
		return "", windows.ERROR_INVALID_NAME
	}
	return base, nil
}

func dosError(err error) error {
	if s, ok := errors.AsType[windows.NTStatus](err); ok {
		return s.Errno()
	}
	return err
}
