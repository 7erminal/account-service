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

type Customer_account_history struct {
	CustomerAccountHistoryId int64              `orm:"auto"`
	CustomerAccount          *Customer_accounts `orm:"rel(fk)"`
	DebitAmount              float64
	CreditAmount             float64
	Reason                   string    `orm:"null"`
	DateCreated              time.Time `orm:"type(datetime)"`
	DateModified             time.Time `orm:"type(datetime)"`
	CreatedBy                int
	ModifiedBy               int
}

func init() {
	orm.RegisterModel(new(Customer_account_history))
}

// AddCustomer_account_history insert a new Customer_account_history into database and returns
// last inserted Id on success.
func AddCustomer_account_history(ctx context.Context, m *Customer_account_history) (id int64, err error) {
	ctx, cancel := observability.WriteContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	id, err = o.InsertWithCtx(ctx, m)
	return
}

// GetCustomer_account_historyById retrieves Customer_account_history by Id. Returns error if
// Id doesn't exist
func GetCustomer_account_historyById(id int64) (v *Customer_account_history, err error) {
	o := orm.NewOrm()
	v = &Customer_account_history{CustomerAccountHistoryId: id}
	if err = o.QueryTable(new(Customer_account_history)).Filter("CustomerAccountHistoryId", id).RelatedSel().One(v); err == nil {
		return v, nil
	}
	return nil, err
}

// GetAllCustomer_account_history retrieves all Customer_account_history matches certain condition. Returns empty list if
// no records exist
func GetAllCustomer_account_history(ctx context.Context, query map[string]string, fields []string, sortby []string, order []string,
	offset int64, limit int64) (ml []interface{}, err error) {
	ctx, cancel := observability.ReadContext(ctx)
	defer cancel()
	o := orm.NewOrm()
	qs := o.QueryTable(new(Customer_account_history))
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

	var l []Customer_account_history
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

// UpdateCustomer_account_history updates Customer_account_history by Id and returns error if
// the record to be updated doesn't exist
func UpdateCustomer_account_historyById(m *Customer_account_history) (err error) {
	o := orm.NewOrm()
	v := Customer_account_history{CustomerAccountHistoryId: m.CustomerAccountHistoryId}
	// ascertain id exists in the database
	if err = o.Read(&v); err == nil {
		_, err = o.Update(m)
	}
	return
}

// DeleteCustomer_account_history deletes Customer_account_history by Id and returns error if
// the record to be deleted doesn't exist
func DeleteCustomer_account_history(id int64) (err error) {
	o := orm.NewOrm()
	v := Customer_account_history{CustomerAccountHistoryId: id}
	// ascertain id exists in the database
	if err = o.Read(&v); err == nil {
		_, err = o.Delete(&Customer_account_history{CustomerAccountHistoryId: id})
	}
	return
}
