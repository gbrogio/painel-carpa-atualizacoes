package main

import (
	"bytes"
	"fmt"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// Folha de teste de cor: a mesma capa 12 vezes numa A4, cada uma com um ajuste
// diferente (mais escuro, mais contraste, mais ciano...). Serve só para comparar
// com o original e descobrir para que lado mexer nas Preferências da impressora.
// Não muda a cor de nenhum material: é um arquivo de teste à parte.

type variacaoCor struct {
	rotulo string
	dica   string
	passos []passoCor
}

type passoCor struct {
	gs      string     // estado gráfico (modo de mistura + transparência)
	cor     [3]float64 // retângulo por cima com esta cor...
	repetir bool       // ...ou a própria capa de novo por cima
}

var variacoesCor = []variacaoCor{
	{"1 · Como está agora", "não mexer", nil},
	{"2 · Mais escuro", "Brilho −5", []passoCor{{gs: "Mul", cor: [3]float64{0.92, 0.92, 0.92}}}},
	{"3 · Bem mais escuro", "Brilho −10", []passoCor{{gs: "Mul", cor: [3]float64{0.84, 0.84, 0.84}}}},
	{"4 · Mais claro", "Brilho +5", []passoCor{{gs: "Scr", cor: [3]float64{0.09, 0.09, 0.09}}}},
	{"5 · Mais contraste", "Contraste +10", []passoCor{{gs: "Ov35", repetir: true}}},
	{"6 · Bem mais contraste", "Contraste +20", []passoCor{{gs: "Ov70", repetir: true}}},
	{"7 · Menos cor (saturação)", "Saturação −10", []passoCor{{gs: "Sat25", cor: [3]float64{0.5, 0.5, 0.5}}}},
	{"8 · Mais escuro + contraste", "Brilho −5 e Contraste +10", []passoCor{{gs: "Mul", cor: [3]float64{0.92, 0.92, 0.92}}, {gs: "Ov35", repetir: true}}},
	{"9 · Mais ciano (azul)", "Ciano +5", []passoCor{{gs: "Mul", cor: [3]float64{0.90, 1, 1}}}},
	{"10 · Mais magenta (rosa)", "Magenta +5", []passoCor{{gs: "Mul", cor: [3]float64{1, 0.90, 1}}}},
	{"11 · Mais amarelo", "Amarelo +5", []passoCor{{gs: "Mul", cor: [3]float64{1, 1, 0.88}}}},
	{"12 · Menos amarelo", "Amarelo −5", []passoCor{{gs: "Mul", cor: [3]float64{0.93, 0.93, 1}}}},
}

func gsMistura(ctx *model.Context, modo string, alfa float64) (types.IndirectRef, error) {
	ir, err := ctx.IndRefForNewObject(types.Dict(map[string]types.Object{
		"Type": types.Name("ExtGState"), "BM": types.Name(modo),
		"ca": types.Float(alfa), "CA": types.Float(alfa),
	}))
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ir, nil
}

func montarTesteCor(entrada, saida string, pagina int) error {
	ctx, err := lerPDF(entrada)
	if err != nil {
		return err
	}
	if pagina < 1 || pagina > ctx.PageCount {
		pagina = 1
	}
	mt := novoMontador(ctx)
	es, err := novoEscritor(ctx, 0)
	if err != nil {
		return err
	}
	es.gsExtra = types.Dict(map[string]types.Object{})
	for nome, def := range map[string]struct {
		modo string
		alfa float64
	}{"Mul": {"Multiply", 1}, "Scr": {"Screen", 1}, "Ov35": {"Overlay", 0.35}, "Ov70": {"Overlay", 0.7}, "Sat25": {"Saturation", 0.25}} {
		ir, err := gsMistura(ctx, def.modo, def.alfa)
		if err != nil {
			return err
		}
		es.gsExtra[nome] = ir
	}

	ir, cx, err := mt.forma(pagina)
	if err != nil {
		return err
	}
	xo := types.NewDict()
	xo.Insert("C", ir)
	sw, sh := cx.Width(), cx.Height()
	// capa inteira (frente + verso deitada): usa só a metade da direita, que é a frente
	fx, fw := 0.0, sw
	if sw > sh*1.2 {
		fx, fw = sw/2, sw/2
	}

	pw, ph := a4A, a4L
	m := 8 * ptPMM
	rot := 19.0 // altura do rótulo (2 linhas)
	col, lin := 3, 4
	gap := 3 * ptPMM
	cw := (pw - 2*m - float64(col-1)*gap) / float64(col)
	chTot := (ph - 2*m - 14 - float64(lin-1)*gap) / float64(lin)
	ch := chTot - rot
	s := min(cw/fw, ch/sh)
	iw, ih := fw*s, sh*s

	var buf bytes.Buffer
	buf.WriteString("BT /FC1 9 Tf 0 g ")
	fmt.Fprintf(&buf, "%.2f %.2f Td (%s) Tj ET\n", m, ph-m-8, textoColofao("Teste de cor — compare com o original, escolha o número mais parecido e ajuste as Preferências da impressora (valores aproximados)."))
	for i, v := range variacoesCor {
		c, l := i%col, i/col
		x := m + float64(c)*(cw+gap) + (cw-iw)/2
		y := ph - m - 14 - float64(l)*(chTot+gap) - ih
		fmt.Fprintf(&buf, "q %.3f %.3f %.3f %.3f re W n\n", x, y, iw, ih)
		desenho := fmt.Sprintf("q %.5f 0 0 %.5f %.3f %.3f cm /C Do Q\n", s, s, x-fx*s, y)
		buf.WriteString(desenho)
		for _, p := range v.passos {
			if p.repetir {
				fmt.Fprintf(&buf, "q /%s gs %sQ\n", p.gs, desenho)
			} else {
				fmt.Fprintf(&buf, "q /%s gs %.3f %.3f %.3f rg %.3f %.3f %.3f %.3f re f Q\n", p.gs, p.cor[0], p.cor[1], p.cor[2], x, y, iw, ih)
			}
		}
		buf.WriteString("Q\n")
		fmt.Fprintf(&buf, "q 0.6 G 0.4 w %.3f %.3f %.3f %.3f re S Q\n", x, y, iw, ih)
		fmt.Fprintf(&buf, "BT /FC1 8 Tf 0 g %.2f %.2f Td (%s) Tj ET\n", x, y-8, textoColofao(v.rotulo))
		fmt.Fprintf(&buf, "BT /FC1 7 Tf 0.35 g %.2f %.2f Td (%s) Tj ET\n", x, y-16, textoColofao("na impressora: "+v.dica))
	}
	if err := es.pagina(pw, ph, buf.Bytes(), xo, true); err != nil {
		return err
	}
	return es.gravar(saida)
}
