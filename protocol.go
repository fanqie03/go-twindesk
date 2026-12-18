package main

import "encoding/binary"

const (
	heartbeat int32 = iota
	enter
	motion
	button
	key
	leave
	character
	goodbye
	displayLayout
	placeScreens
	placeWhole
	enterScreen
	leaveScreen
)

const padMode int32 = -1

// enter 的 A 为沿边位置（0~65535），B 为方向；motion 的 A/B 为有符号位移。
type event struct{ Kind, A, B int32 }

func (e event) encode(buf *[12]byte) {
	binary.LittleEndian.PutUint32(buf[:4], uint32(e.Kind))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(e.A))
	binary.LittleEndian.PutUint32(buf[8:], uint32(e.B))
}
func decodeFrame(buf *[12]byte) event {
	return event{int32(binary.LittleEndian.Uint32(buf[:4])), int32(binary.LittleEndian.Uint32(buf[4:8])), int32(binary.LittleEndian.Uint32(buf[8:]))}
}
