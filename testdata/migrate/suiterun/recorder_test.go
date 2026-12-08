package sample

type recorder struct{ calls int }

func (r *recorder) record() int {
	r.calls++
	return r.calls
}
