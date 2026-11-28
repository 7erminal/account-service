package models

import (
	"account_service/observability"
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/beego/beego/v2/client/orm"
)

type Customer_accounts struct {
	CustomerAccountId int64      `orm:"auto"`
	Customer          *Customers `orm:"rel(fk);column(customer_id)"`
	AccountNumber     string     `orm:"size(100)"`
	AccountAlias      string     `orm:"size(255)"`
	AccountType       string     `orm:"size(255);null"`
	Reference         string     `orm:"size(100);null"`
	Balance           float64
	FrozenAmount      float64
	BalanceBefore     float64
	DateCreated       time.Time `orm:"type(datetime)"`
	DateModified      time.Time `orm:"type(datetime)"`
	CreatedBy         int
	ModifiedBy        int
	Active            int
}

func init() {
	orm.RegisterModel(new(Customer_accounts))
}

// AddCustomer_accounts insert a new Customer_accounts into database and returns
// last inserted Id on success.
func AddCustomer_accounts(ctx context.Context, m *Customer_accounts) (id int64, err error) {
	ctx, cancel := observability.WriteContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	id, err = o.InsertWithCtx(ctx, m)
	return
}

// GetCustomer_accountsById retrieves Customer_accounts by Id. Returns error if
// Id doesn't exist
func GetCustomer_accountsById(ctx context.Context, id int64) (v *Customer_accounts, err error) {
	ctx, cancel := observability.ReadContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	v = &Customer_accounts{CustomerAccountId: id}
	if err = o.QueryTable(new(Customer_accounts)).Filter("CustomerAccountId", id).RelatedSel().OneWithCtx(ctx, v); err == nil {
		return v, nil
	}
	return nil, err
}

// GetCustomer_accountsByAccountNumber retrieves Customer_accounts by account number. Returns error if
// Id doesn't exist
func GetCustomer_accountsByAccountNumber(ctx context.Context, accountNumber string) (v *Customer_accounts, err error) {
	ctx, cancel := observability.ReadContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	v = &Customer_accounts{AccountNumber: accountNumber}
	if err = o.QueryTable(new(Customer_accounts)).Filter("AccountNumber", accountNumber).RelatedSel().OneWithCtx(ctx, v); err == nil {
		return v, nil
	}
	return nil, err
}

// GetAllCustomer_accounts retrieves all Customer_accounts matches certain condition. Returns empty list if
// no records exist
func GetAllCustomer_accounts(ctx context.Context, query map[string]string, fields []string, sortby []string, order []string,
	offset int64, limit int64) (ml []interface{}, err error) {
	ctx, cancel := observability.ReadContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	qs := o.QueryTable(new(Customer_accounts))

	// query k=v
	for k, v := range query {
		// rewrite dot-notation to Object__Attribute
		k = strings.Replace(k, ".", "__", -1)
		qs = qs.Filter(k, v)
	}
	// order by:
	var sortFields []string
	if len(sortby) != 0 {
		if len(sortby) == len(order) {
			// 1) for each sort field, there is an associated order
			for i, v := range sortby {
				orderby := ""
				if order[i] == "desc" {
					orderby = "-" + v
				} else if order[i] == "asc" {
					orderby = v
				} else {
					return nil, errors.New("Error: Invalid order. Must be either [asc|desc]")
				}
				sortFields = append(sortFields, orderby)
			}
			qs = qs.OrderBy(sortFields...)
		} else if len(sortby) != len(order) && len(order) == 1 {
			// 2) there is exactly one order, all the sorted fields will be sorted by this order
			for _, v := range sortby {
				orderby := ""
				if order[0] == "desc" {
					orderby = "-" + v
				} else if order[0] == "asc" {
					orderby = v
				} else {
					return nil, errors.New("Error: Invalid order. Must be either [asc|desc]")
				}
				sortFields = append(sortFields, orderby)
			}
		} else if len(sortby) != len(order) && len(order) != 1 {
			return nil, errors.New("Error: 'sortby', 'order' sizes mismatch or 'order' size is not 1")
		}
	} else {
		if len(order) != 0 {
			return nil, errors.New("Error: unused 'order' fields")
		}
	}

	var l []Customer_accounts
	qs = qs.OrderBy(sortFields...).RelatedSel()
	if _, err = qs.Limit(limit, offset).AllWithCtx(ctx, &l, fields...); err == nil {
		if len(fields) == 0 {
			for _, v := range l {
				ml = append(ml, v)
			}
		} else {
			// trim unused fields
			for _, v := range l {
				m := make(map[string]interface{})
				val := reflect.ValueOf(v)
				for _, fname := range fields {
					m[fname] = val.FieldByName(fname).Interface()
				}
				ml = append(ml, m)
			}
		}
		return ml, nil
	}
	return nil, err
}

// UpdateCustomer_accounts updates Customer_accounts by Id and returns error if
// the record to be updated doesn't exist
func UpdateCustomer_accountsById(ctx context.Context, m *Customer_accounts) (err error) {
	ctx, cancel := observability.WriteContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	v := Customer_accounts{CustomerAccountId: m.CustomerAccountId}
	// ascertain id exists in the database
	if err = o.ReadWithCtx(ctx, &v); err == nil {
		_, err = o.UpdateWithCtx(ctx, m)
	}
	return
}

// DeleteCustomer_accounts deletes Customer_accounts by Id and returns error if
// the record to be deleted doesn't exist
func DeleteCustomer_accounts(ctx context.Context, id int64) (err error) {
	ctx, cancel := observability.WriteContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	v := Customer_accounts{CustomerAccountId: id}
	// ascertain id exists in the database
	if err = o.ReadWithCtx(ctx, &v); err == nil {
		_, err = o.DeleteWithCtx(ctx, &Customer_accounts{CustomerAccountId: id})
	}
	return
}
