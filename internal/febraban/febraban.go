// Package febraban implementa a geração do código de barras (44 posições) e da
// linha digitável (47 posições) de boletos de cobrança, conforme o layout
// FEBRABAN, incluindo os dígitos verificadores (módulo 10 e módulo 11).
//
// ATENÇÃO: o "campo livre" (25 posições) varia por banco/carteira. Aqui usamos
// um layout genérico e documentado (ver CampoLivrePadrao). Para um banco
// específico, implemente CampoLivreFunc com o layout oficial daquele banco.
package febraban

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Data base do fator de vencimento definido pela FEBRABAN.
var baseVencimento = time.Date(1997, 10, 7, 0, 0, 0, 0, time.UTC)

// Entrada agrega os dados necessários para montar o boleto.
type Entrada struct {
	CodigoBanco string    // 3 dígitos, ex.: "001"
	Moeda       string    // 1 dígito, "9" = Real
	Vencimento  time.Time
	ValorCents  int64     // valor em centavos
	CampoLivre  string    // 25 dígitos (ver CampoLivrePadrao)
}

// CampoLivrePadrao monta um campo livre genérico de 25 posições no formato:
//
//	carteira(2) + agência(4) + conta(8) + nosso número(11) = 25
//
// É um layout DIDÁTICO. Bancos reais têm layouts próprios — troque conforme
// o manual de cobrança do banco/convênio.
func CampoLivrePadrao(carteira, agencia, conta, nossoNumero string) (string, error) {
	cl := padLeft(onlyDigits(carteira), 2) +
		padLeft(onlyDigits(agencia), 4) +
		padLeft(onlyDigits(conta), 8) +
		padLeft(onlyDigits(nossoNumero), 11)
	if len(cl) != 25 {
		return "", fmt.Errorf("campo livre deve ter 25 dígitos, gerou %d", len(cl))
	}
	return cl, nil
}

// Boleto é o resultado: código de barras e linha digitável já com DVs.
type Boleto struct {
	CodigoBarras   string // 44 dígitos
	LinhaDigitavel string // 47 dígitos (sem máscara)
}

// Gerar monta o código de barras e a linha digitável a partir da Entrada.
func Gerar(e Entrada) (Boleto, error) {
	if len(onlyDigits(e.CodigoBanco)) == 0 {
		return Boleto{}, errors.New("código do banco vazio")
	}
	if len(e.CampoLivre) != 25 || !isDigits(e.CampoLivre) {
		return Boleto{}, errors.New("campo livre deve ter exatamente 25 dígitos")
	}
	if e.ValorCents <= 0 {
		return Boleto{}, errors.New("valor deve ser positivo")
	}
	moeda := e.Moeda
	if moeda == "" {
		moeda = "9"
	}

	banco := padLeft(onlyDigits(e.CodigoBanco), 3)
	fator := fatorVencimento(e.Vencimento)
	valor := fmt.Sprintf("%010d", e.ValorCents)

	// Código de barras SEM o DV geral (posição 5) — 43 dígitos:
	// banco(3) + moeda(1) + fator(4) + valor(10) + campoLivre(25)
	semDV := banco + moeda + fator + valor + e.CampoLivre
	if len(semDV) != 43 {
		return Boleto{}, fmt.Errorf("código base deveria ter 43 dígitos, tem %d", len(semDV))
	}

	dvGeral := mod11Barras(semDV)
	barras := banco + moeda + fmt.Sprintf("%d", dvGeral) + fator + valor + e.CampoLivre
	if len(barras) != 44 {
		return Boleto{}, fmt.Errorf("código de barras deveria ter 44 dígitos, tem %d", len(barras))
	}

	linha := linhaDigitavel(barras)
	return Boleto{CodigoBarras: barras, LinhaDigitavel: linha}, nil
}

// linhaDigitavel converte o código de barras (44) na linha digitável (47).
//
// Campos:
//
//	Campo 1: barras[0:4]  + barras[19:24] (9) + DV mod10  -> 10 dígitos
//	Campo 2: barras[24:34] (10)               + DV mod10  -> 11 dígitos
//	Campo 3: barras[34:44] (10)               + DV mod10  -> 11 dígitos
//	Campo 4: barras[4:5]   (DV geral)                     -> 1  dígito
//	Campo 5: barras[5:19]  (fator + valor)               -> 14 dígitos
func linhaDigitavel(barras string) string {
	campo1 := barras[0:4] + barras[19:24]
	campo1 += itoa(mod10(campo1))

	campo2 := barras[24:34]
	campo2 += itoa(mod10(campo2))

	campo3 := barras[34:44]
	campo3 += itoa(mod10(campo3))

	campo4 := barras[4:5]      // DV geral
	campo5 := barras[5:19]     // fator vencimento (4) + valor (10)

	return campo1 + campo2 + campo3 + campo4 + campo5
}

// FormatarLinha aplica a máscara visual usual na linha digitável de 47 dígitos:
//
//	AAAAA.AAAAA AAAAA.AAAAAA AAAAA.AAAAAA A AAAAAAAAAAAAAA
func FormatarLinha(linha string) string {
	if len(linha) != 47 {
		return linha
	}
	return fmt.Sprintf("%s.%s %s.%s %s.%s %s %s",
		linha[0:5], linha[5:10],
		linha[10:15], linha[15:21],
		linha[21:26], linha[26:32],
		linha[32:33],
		linha[33:47],
	)
}

// fatorVencimento retorna 4 dígitos = dias desde 07/10/1997.
// Trata o "rollover" FEBRABAN de 22/02/2025 (após 9999 volta para 1000).
func fatorVencimento(venc time.Time) string {
	v := time.Date(venc.Year(), venc.Month(), venc.Day(), 0, 0, 0, 0, time.UTC)
	dias := int(v.Sub(baseVencimento).Hours() / 24)
	if dias < 0 {
		dias = 0
	}
	if dias > 9999 {
		dias = ((dias - 1000) % 9000) + 1000
	}
	return fmt.Sprintf("%04d", dias)
}

// mod10 calcula o dígito verificador módulo 10 (pesos 2,1,2,1,... da direita
// para a esquerda; dígitos > 9 têm seus algarismos somados).
func mod10(num string) int {
	soma, peso := 0, 2
	for i := len(num) - 1; i >= 0; i-- {
		p := int(num[i]-'0') * peso
		if p > 9 {
			p = p/10 + p%10
		}
		soma += p
		if peso == 2 {
			peso = 1
		} else {
			peso = 2
		}
	}
	resto := soma % 10
	if resto == 0 {
		return 0
	}
	return 10 - resto
}

// mod11Barras calcula o DV geral do código de barras (pesos de 2 a 9,
// ciclando). Se o DV resultar em 0, 10 ou 11, usa-se 1.
func mod11Barras(num string) int {
	soma, peso := 0, 2
	for i := len(num) - 1; i >= 0; i-- {
		soma += int(num[i]-'0') * peso
		peso++
		if peso > 9 {
			peso = 2
		}
	}
	dv := 11 - (soma % 11)
	if dv == 0 || dv == 10 || dv == 11 {
		return 1
	}
	return dv
}

// ---- utilidades ----

func padLeft(s string, n int) string {
	if len(s) >= n {
		return s[len(s)-n:]
	}
	return strings.Repeat("0", n-len(s)) + s
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }
