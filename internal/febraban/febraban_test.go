package febraban

import (
	"testing"
	"time"
)

func TestMod10(t *testing.T) {
	// Caso conhecido do algoritmo módulo 10 FEBRABAN (campo 1 de um exemplo real).
	cases := map[string]int{
		"0019373700000000001": 2,
	}
	for in, want := range cases {
		if got := mod10(in); got != want {
			t.Errorf("mod10(%q) = %d, quer %d", in, got, want)
		}
	}
}

func TestGerar_TamanhosEDigitos(t *testing.T) {
	cl, err := CampoLivrePadrao("17", "1234", "00012345", "12345678901")
	if err != nil {
		t.Fatalf("campo livre: %v", err)
	}

	b, err := Gerar(Entrada{
		CodigoBanco: "001",
		Moeda:       "9",
		Vencimento:  time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC),
		ValorCents:  15075, // R$ 150,75
		CampoLivre:  cl,
	})
	if err != nil {
		t.Fatalf("Gerar: %v", err)
	}

	if len(b.CodigoBarras) != 44 {
		t.Errorf("código de barras deve ter 44 dígitos, tem %d", len(b.CodigoBarras))
	}
	if len(b.LinhaDigitavel) != 47 {
		t.Errorf("linha digitável deve ter 47 dígitos, tem %d", len(b.LinhaDigitavel))
	}
	if !isDigits(b.CodigoBarras) || !isDigits(b.LinhaDigitavel) {
		t.Error("saída deve conter apenas dígitos")
	}

	// A linha digitável deve ser autoconsistente: os campos 1..3 têm DV mod10
	// e devem validar.
	linha := b.LinhaDigitavel
	campos := []string{linha[0:10], linha[10:21], linha[21:32]}
	for i, c := range campos {
		corpo, dv := c[:len(c)-1], int(c[len(c)-1]-'0')
		if mod10(corpo) != dv {
			t.Errorf("campo %d com DV inválido: %s", i+1, c)
		}
	}
}

func TestFatorVencimento(t *testing.T) {
	// 03/07/2000 é o fator 1000 histórico.
	if got := fatorVencimento(time.Date(2000, 7, 3, 0, 0, 0, 0, time.UTC)); got != "1000" {
		t.Errorf("fator para 03/07/2000 = %s, quer 1000", got)
	}
}
