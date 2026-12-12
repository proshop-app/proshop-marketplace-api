package postgres

import "github.com/proshop-app/proshop-marketplace/pkg/errs"

// ErrIdentityStorage сообщает об отказе хранилища привязок безопасным для клиента сообщением.
var ErrIdentityStorage = errs.New(errs.Unavailable, "identity.mapping_unavailable", "данные входа недоступны")

var errBuyerData = errs.New(errs.Internal, "buyer.storage_data", "ошибка данных покупателя в хранилище")

var errCartData = errs.New(errs.Internal, "cart.storage_data", "ошибка данных корзины в хранилище")
