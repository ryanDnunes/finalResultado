// Multiplicação de matrizes: versão paralela com MPI (github.com/mvneves/gompi).
//
// Uso: mpirun -np P ./paralelo [-n 5000]
//
// As funções geraMatrizes, multiplica e verifica (no fim deste arquivo) são
// cópia exata da versão sequencial, sem alteração.
//
// Divisão do trabalho: decomposição por blocos de linhas de A. O processo r
// calcula um bloco contíguo de linhas de C. Se N não é divisível por P, os
// primeiros N%P processos recebem uma linha a mais. Cada processo precisa do
// seu bloco de A e da matriz B inteira.
//
// Comunicação (somente Send/Recv ponto a ponto):
//   rank 0 -> r : bloco de A (tag 0) e B inteira (tag 1)
//   r -> rank 0 : bloco de C (tag 2) e tempo de cálculo (tag 3)
// O rank 0 também calcula o seu próprio bloco.
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"time"

	mpi "github.com/mvneves/gompi"
)

// Semente fixa: as duas versões geram as mesmas matrizes.
const semente = 42

const (
	tagA     = 0
	tagB     = 1
	tagC     = 2
	tagTempo = 3
)

// linhasDe devolve o intervalo de linhas [ini, fim) de C que o processo r calcula.
func linhasDe(r, n, p int) (ini, fim int) {
	base, resto := n/p, n%p
	if r < resto {
		ini = r * (base + 1)
		fim = ini + base + 1
	} else {
		ini = resto*(base+1) + (r-resto)*base
		fim = ini + base
	}
	return ini, fim
}

func main() {
	n := flag.Int("n", 5000, "dimensão das matrizes")
	flag.Parse()

	mpi.Init()
	defer mpi.Finalize()
	comm := mpi.NewComm(true)
	rank := comm.GetRank()
	p := comm.GetSize()
	N := *n

	ini, fim := linhasDe(rank, N, p)

	if rank != 0 {
		// ---- processos de trabalho ----
		tCalc := 0.0
		if fim > ini {
			Ab := make([]float64, (fim-ini)*N)
			B := make([]float64, N*N)
			Cb := make([]float64, (fim-ini)*N)
			comm.Recv(Ab, 0, tagA)
			comm.Recv(B, 0, tagB)

			t0 := time.Now()
			multiplica(Ab, B, Cb, N)
			tCalc = time.Since(t0).Seconds()

			comm.Send(Cb, 0, tagC)
		}
		comm.Send([]float64{tCalc}, 0, tagTempo)
		return
	}

	// ---- rank 0 ----
	host, _ := os.Hostname()
	fmt.Printf("Paralelo: N=%d, processos=%d, host(rank 0)=%s\n", N, p, host)

	inicio := time.Now()

	// fase 1: geração (somente o rank 0)
	A, B := geraMatrizes(N)
	t1 := time.Now()

	// fase 2: distribuição (bloco de A e B inteira para cada processo)
	for r := 1; r < p; r++ {
		rini, rfim := linhasDe(r, N, p)
		if rfim == rini {
			continue
		}
		comm.Send(A[rini*N:rfim*N], r, tagA)
		comm.Send(B, r, tagB)
	}
	t2 := time.Now()

	// fase 3: cálculo do bloco do próprio rank 0
	C := make([]float64, N*N)
	multiplica(A[ini*N:fim*N], B, C[ini*N:fim*N], N)
	t3 := time.Now()

	// fase 4: coleta dos blocos de C e dos tempos de cálculo
	tCalc := make([]float64, p)
	tCalc[0] = t3.Sub(t2).Seconds()
	for r := 1; r < p; r++ {
		rini, rfim := linhasDe(r, N, p)
		if rfim > rini {
			comm.Recv(C[rini*N:rfim*N], r, tagC)
		}
		t := make([]float64, 1)
		comm.Recv(t, r, tagTempo)
		tCalc[r] = t[0]
	}
	t4 := time.Now()

	tGer := t1.Sub(inicio).Seconds()
	tDist := t2.Sub(t1).Seconds()
	tCal := t3.Sub(t2).Seconds()
	tCol := t4.Sub(t3).Seconds()
	tTotal := t4.Sub(inicio).Seconds() // termina quando o processo mais lento entregou

	min, max := tCalc[0], tCalc[0]
	for _, t := range tCalc {
		if t < min {
			min = t
		}
		if t > max {
			max = t
		}
	}

	fmt.Printf("Tempo de geração:       %.3f s\n", tGer)
	fmt.Printf("Tempo de distribuição:  %.3f s\n", tDist)
	fmt.Printf("Tempo de cálculo:       %.3f s   (rank 0)\n", tCal)
	fmt.Printf("Tempo de coleta:        %.3f s   (inclui a espera pelo processo mais lento)\n", tCol)
	fmt.Printf("Tempo total:            %.3f s\n", tTotal)
	fmt.Printf("Cálculo mínimo/máximo entre processos: %.3f s / %.3f s\n", min, max)
	for r, t := range tCalc {
		fmt.Printf("Cálculo do processo %d: %.3f s\n", r, t)
	}
	verifica(C, N)
}

// geraMatrizes devolve as matrizes A e B, de dimensão n×n, guardadas em
// slices unidimensionais linha a linha: o elemento [i][j] fica na posição i*n + j.
func geraMatrizes(n int) (A, B []float64) {
	rng := rand.New(rand.NewSource(semente))
	A = make([]float64, n*n)
	B = make([]float64, n*n)
	for i := range A {
		A[i] = rng.Float64()
	}
	for i := range B {
		B[i] = rng.Float64()
	}
	return A, B
}

// multiplica calcula C = A × B para um bloco de linhas de A.
// A e C têm o mesmo número de linhas (len(A)/n); B é a matriz n×n inteira.
//
// Os laços estão na ordem i-k-j: o laço interno percorre uma linha de B e
// uma linha de C, posições contíguas na memória, o que aproveita a cache.
func multiplica(A, B, C []float64, n int) {
	linhas := len(A) / n
	for i := 0; i < linhas; i++ {
		ci := C[i*n : (i+1)*n]
		for j := range ci {
			ci[j] = 0
		}
		for k := 0; k < n; k++ {
			a := A[i*n+k]
			bk := B[k*n : (k+1)*n]
			for j := range ci {
				ci[j] += a * bk[j]
			}
		}
	}
}

// verifica imprime os quatro cantos de C e a soma de todos os elementos.
// A saída deve ser idêntica nas versões sequencial e paralela.
func verifica(C []float64, n int) {
	fmt.Println("Verificação:")
	fmt.Printf("  C[0][0]     = %.15f\n", C[0])
	fmt.Printf("  C[0][N-1]   = %.15f\n", C[n-1])
	fmt.Printf("  C[N-1][0]   = %.15f\n", C[(n-1)*n])
	fmt.Printf("  C[N-1][N-1] = %.15f\n", C[(n-1)*n+n-1])
	soma := 0.0
	for _, v := range C {
		soma += v
	}
	fmt.Printf("  Checksum    = %.15f\n", soma)
}
