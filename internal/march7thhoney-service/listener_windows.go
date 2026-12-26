//go:build windows

package march7thhoneyService

import (
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetExtendedTcpTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

const tcpTableOwnerPidListener = 3

// listenerExe returns the executable listening on a TCP port, or "" when it cannot be determined.
func listenerExe(port uint16) string {
	// Offsets of the local port and the owning PID in MIB_TCPROW_OWNER_PID and MIB_TCP6ROW_OWNER_PID.
	for _, table := range []struct{ family, rowSize, portOffset, pidOffset uint32 }{
		{windows.AF_INET, 24, 8, 20},
		{windows.AF_INET6, 56, 20, 52},
	} {
		if pid := findListenerPid(readTcpTable(table.family), port, table.rowSize, table.portOffset, table.pidOffset); pid != 0 {
			return processPath(pid)
		}
	}
	return ""
}

func readTcpTable(family uint32) []byte {
	size := uint32(16 * 1024)
	for range 5 {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)),
			0, uintptr(family), tcpTableOwnerPidListener, 0)
		switch windows.Errno(ret) {
		case windows.ERROR_SUCCESS:
			return buf
		case windows.ERROR_INSUFFICIENT_BUFFER:
			continue // size now holds the required length
		default:
			return nil
		}
	}
	return nil
}

// findListenerPid scans a table: a uint32 row count followed by the rows. Ports are in network byte order.
func findListenerPid(table []byte, port uint16, rowSize, portOffset, pidOffset uint32) uint32 {
	if len(table) < 4 {
		return 0
	}
	count := binary.LittleEndian.Uint32(table)
	for i := range count {
		start := 4 + int(i)*int(rowSize)
		if start+int(rowSize) > len(table) {
			break
		}
		row := table[start:]
		if binary.BigEndian.Uint16(row[portOffset:]) == port {
			return binary.LittleEndian.Uint32(row[pidOffset:])
		}
	}
	return 0
}

func processPath(pid uint32) string {
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(handle)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(handle, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}
