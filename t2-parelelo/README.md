# T2: versão paralela (MPI em Go)

Compilar no frontend, com o ambiente da aula 19:

```bash
source ~/lad-go-mpi/setup.sh
sed 's/^module .*/module paralelo/' ~/lad-go-mpi/go.mod > go.mod   # mesma versão do gompi do lad-go-mpi
cp ~/lad-go-mpi/go.sum .
go build -o paralelo .
```

Teste rápido (só para ver se funciona; medições são sempre por sbatch):

```bash
salloc -N 1 -n 4
mpirun -np 4 ./paralelo -n 500
```

Medições: ver os comandos `sbatch` no cabeçalho de `paralelo.job`.
