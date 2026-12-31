package router_test

import (
	"testing"

	"github.com/liangbai2333/polynet/internal/router"
	"github.com/liangbai2333/polynet/internal/router/routertest"
)

func BenchmarkCompute(b *testing.B) {
	q := routertest.Large()
	for _, name := range []string{"Cold", "Remembered"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if res := router.Compute(q); len(res.Problems) != 0 || len(res.Memory.Mappings) != 5200 {
					b.Fatal("incomplete snapshot")
				}
			}
		})
		q.Memory = router.Compute(q).Memory
	}
}

func BenchmarkTarget(b *testing.B) {
	q := routertest.Large()
	s := router.Compute(q).Snapshot
	port := q.Nets[1].Port
	remote := [4]byte{10, 0, 199, 23}
	local, ok := s.Net(port).Local(remote)
	if !ok {
		b.Fatal("no mapping")
	}
	b.ReportAllocs()
	for b.Loop() {
		if dst, ok := s.Target(local); !ok || dst.Port != port || dst.Remote != remote {
			b.Fatal("wrong target")
		}
	}
}
