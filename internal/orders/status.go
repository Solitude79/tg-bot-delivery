package orders

import "errors"

// ErrInvalidTransition — попытка недопустимого перехода статуса.
var ErrInvalidTransition = errors.New("invalid status transition")

// Status — состояние заказа.
type Status string

const (
	New       Status = "new"
	InTransit Status = "in_transit"
	Ready     Status = "ready"
	Issued    Status = "issued"
	Cancelled Status = "cancelled"
	Problem   Status = "problem"
	Returning Status = "returning"
)

var transitions = map[Status][]Status{
	New:       {InTransit, Cancelled, Problem},
	InTransit: {Ready, Problem},
	Ready:     {Issued, Returning},
	Problem:   {New, Returning},
	Issued:    {},
	Cancelled: {},
	Returning: {},
}

var labels = map[Status]string{
	New:       "Заявка принята",
	InTransit: "В пути",
	Ready:     "Можно забирать",
	Issued:    "Выдана",
	Cancelled: "Отменена",
	Problem:   "Проблема",
	Returning: "Возврат",
}

// CanTransition сообщает, допустим ли переход между статусами.
func CanTransition(from, to Status) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// IsTerminal сообщает, закрыт ли заказ.
func (s Status) IsTerminal() bool {
	return s == Issued || s == Cancelled || s == Returning
}

// IsActive сообщает, участвует ли заказ в работе.
func (s Status) IsActive() bool {
	return s == New || s == InTransit || s == Ready || s == Problem
}

// Label возвращает человекочитаемое название статуса.
func (s Status) Label() string {
	if label, ok := labels[s]; ok {
		return label
	}
	return string(s)
}
