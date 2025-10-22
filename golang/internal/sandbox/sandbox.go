package sandbox

type Runner interface {
	Run(code, stdin string) (exit int, stdout, stderr string, err error)
}
