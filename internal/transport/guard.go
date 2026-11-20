package transport

import (
	"bastion/internal/inventory"
)

// RouteError explains why a route may not be used.
type RouteError struct {
	Msg  string
	Hint string
}

func (e *RouteError) Error() string {
	if e.Hint == "" {
		return e.Msg
	}
	return e.Msg + " " + e.Hint
}

// CheckRoute refuses a route that would expose the user's address when it
// must not: a route that no longer exists (it would silently become
// "direct"), and in Tor-only mode any route whose first hop is not Tor.
func CheckRoute(rt inventory.Route, torOnly bool) error {
	if rt.Missing {
		return &RouteError{
			Msg:  "Маршрут «" + rt.Name + "» не найден — подключение остановлено, чтобы не пойти напрямую.",
			Hint: "Выберите маршрут заново в настройках сервера.",
		}
	}
	if torOnly && !rt.TorFirst() {
		return &RouteError{
			Msg:  "Включён режим «Только через Tor», а этот маршрут идёт мимо Tor: ваш настоящий адрес увидели бы прокси или сервер.",
			Hint: "Смените маршрут сервера на «через Tor» или выключите режим в настройках.",
		}
	}
	return nil
}

// CheckHops is CheckRoute for a bare list of hops.
func CheckHops(hops []inventory.Hop, torOnly bool) error {
	return CheckRoute(inventory.Route{Name: "маршрут", Hops: hops}, torOnly)
}
