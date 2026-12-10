package process

import (
	"context"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

const tcpTableOwnerPIDListener = 3

func listenerPIDs(ctx context.Context, port int) ([]int, error) {
	var pids []int
	for _, spec := range []struct{ family, rowSize, portOffset, pidOffset int }{
		{windows.AF_INET, 24, 8, 20},
		{windows.AF_INET6, 56, 20, 52},
	} {
		table, err := listenerTable(ctx, spec.family)
		if err != nil {
			return nil, err
		}
		count := int(binary.LittleEndian.Uint32(table))
		rows := table[4:]
		if count > len(rows)/spec.rowSize {
			return nil, fmt.Errorf("invalid Windows TCP table")
		}
		for i := 0; i < count; i++ {
			row := rows[i*spec.rowSize:][:spec.rowSize]
			if int(binary.BigEndian.Uint16(row[spec.portOffset:])) == port {
				pids = append(pids, int(binary.LittleEndian.Uint32(row[spec.pidOffset:])))
			}
		}
	}
	return pids, nil
}

func listenerTable(ctx context.Context, family int) ([]byte, error) {
	var size uint32
	var table []byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var pointer *byte
		if len(table) > 0 {
			pointer = &table[0]
		}
		result, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(pointer)), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListener, 0)
		switch result {
		case 0:
			if size < 4 || uint64(size) > uint64(len(table)) {
				return nil, fmt.Errorf("invalid Windows TCP table size")
			}
			return table[:size], nil
		case uintptr(windows.ERROR_INSUFFICIENT_BUFFER):
			if size < 4 || size > 64<<20 {
				return nil, fmt.Errorf("unexpected Windows TCP table size %d", size)
			}
			table = make([]byte, size)
		default:
			return nil, fmt.Errorf("read Windows TCP listeners: %w", windows.Errno(result))
		}
	}
}

func processIdentity(pid int) (string, string, error) {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", "", err
	}
	defer windows.CloseHandle(handle)

	stamp, err := processStamp(handle)
	if err != nil {
		return "", "", err
	}
	var name [32768]uint16
	size := uint32(len(name))
	if err := windows.QueryFullProcessImageName(handle, 0, &name[0], &size); err != nil {
		return "", "", err
	}
	return filepath.Base(windows.UTF16ToString(name[:size])), stamp, nil
}

func processStamp(handle windows.Handle) (string, error) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return "", err
	}
	return strconv.FormatUint(uint64(creation.HighDateTime)<<32|uint64(creation.LowDateTime), 10), nil
}

func (o PortOwner) Stop(ctx context.Context) error {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(o.PID))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)

	stamp, err := processStamp(handle)
	if err != nil {
		return err
	}
	if stamp != o.stamp {
		return fmt.Errorf("PID %d no longer matches the confirmed process", o.PID)
	}
	if err := o.verify(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := windows.TerminateProcess(handle, 1); err != nil {
		return err
	}
	for {
		state, err := windows.WaitForSingleObject(handle, 100)
		if err != nil {
			return err
		}
		if state == windows.WAIT_OBJECT_0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}
