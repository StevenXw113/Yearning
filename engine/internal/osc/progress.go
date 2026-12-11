package osc

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"sync"
)

var oscReplicaIDs sync.Map
var ghostLoadPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*=[0-9]+(?:,[A-Za-z_][A-Za-z_0-9]*=[0-9]+)*$`)
var ghostProgressPattern = regexp.MustCompile(`^Copy: ([0-9]+)/([0-9]+) ([0-9]+(?:\.[0-9]+)?)%; Applied: ([0-9]+); Backlog: ([0-9]+)/([0-9]+);`)

func safeOSCProgress(line string) string {
	parts := ghostProgressPattern.FindStringSubmatch(line)
	if len(parts) == 0 {
		return ""
	}
	values := make([]uint64, 0, 5)
	for _, index := range []int{1, 2, 4, 5, 6} {
		value, err := strconv.ParseUint(parts[index], 10, 64)
		if err != nil {
			return ""
		}
		values = append(values, value)
	}
	percent, err := strconv.ParseFloat(parts[3], 64)
	if err != nil || percent > 100 || values[0] > values[1] || values[3] > values[4] {
		return ""
	}
	return fmt.Sprintf("Copy: %d/%d %.1f%%; Applied: %d; Backlog: %d/%d", values[0], values[1], percent, values[2], values[3], values[4])
}

func reserveOSCReplicaID() (uint32, func(), error) {
	for i := 0; i < 16; i++ {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return 0, nil, errors.New("OSC 复制标识生成失败")
		}
		id := binary.BigEndian.Uint32(raw[:])
		if id == 0 {
			continue
		}
		if _, loaded := oscReplicaIDs.LoadOrStore(id, true); !loaded {
			return id, func() { oscReplicaIDs.Delete(id) }, nil
		}
	}
	return 0, nil, errors.New("OSC 复制标识分配失败")
}
