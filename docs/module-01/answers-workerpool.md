
## Задача 1. Пул воркеров



### Тесты:

``` bash
alex@Alexaders-MacBook-Air orders % go test -v -bench=.  ./labs/workerpool/
=== RUN   TestWorkerpoolLimite
--- PASS: TestWorkerpoolLimite (1.15s)
=== RUN   TestWorkerpoolCancelContext
    workerpool_test.go:80: Finished jobs: 10
--- PASS: TestWorkerpoolCancelContext (0.00s)
goos: darwin
goarch: arm64
pkg: github.com/gulmix/orders/labs/workerpool
cpu: Apple M3
BenchmarkWorkerpoolRun
BenchmarkWorkerpoolRun/n=1
BenchmarkWorkerpoolRun/n=1-8                   1        1146918875 ns/op           17256 B/op          8 allocs/op
BenchmarkWorkerpoolRun/n=4
BenchmarkWorkerpoolRun/n=4-8                   4         286396614 ns/op           17592 B/op         13 allocs/op
BenchmarkWorkerpoolRun/n=16
BenchmarkWorkerpoolRun/n=16-8                 15          72133508 ns/op           21404 B/op         44 allocs/op
BenchmarkWorkerpoolRun/n=64
BenchmarkWorkerpoolRun/n=64-8                 64          18483804 ns/op           29726 B/op        145 allocs/op
PASS
ok      github.com/gulmix/orders/labs/workerpool        6.553s
```

### Что видно:
1) По тесту 1: Сама работа считает сколько их и проверяет чтобы их работало не больше n штук
2) По тесту 2: Отменяем контекст когда запущено 10 задач, отменяем контекст и смотрим чтобы не запустилась новая
3) По бенчмарку: На выполнение всех 1000 работ уходит ~ 1146мс, 286мс, 72мс, 18мс при n=1,4,16,64 соответственно (job ~ 1 мс).

### ? Вопросы:
1. в makefile go test идут без бенчмарков. Праивльно я ли сделал что оставил тесты без бенчмарков и не менял makefile? (наверное в реале  бенчмарки запускали отдельно, а не в тестах) 