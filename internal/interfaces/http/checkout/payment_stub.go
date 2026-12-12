package checkout

import (
	"html/template"
	"net/http"
)

var paymentTemplate = template.Must(template.New("payment").Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Оплата покупки</title></head><body><main>
<h1>Оплата покупки</h1><p>Тестовая касса. Деньги не списываются.</p>
{{if .Paid}}<p>Покупка оплачена</p>{{else}}
<p>К оплате: <strong>{{.Amount}} ₽</strong></p>
<form method="post" action="{{.Path}}/confirm"><button type="submit">Оплатить</button></form>
<form method="post" action="{{.Path}}/cancel"><button type="submit">Отказаться</button></form>
{{end}}<p><a href="{{.ReturnURL}}">Вернуться к покупке</a></p>
</main></body></html>`))

type paymentPage struct {
	ReturnURL string
	Amount    string
	Path      string
	Paid      bool
}

func (w *paymentResponse) Header() http.Header { return w.header }

func (w *paymentResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}

func (w *paymentResponse) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(body)
}
