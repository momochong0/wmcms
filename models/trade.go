package models

import (
	"strings"
	"time"
)

// Product 的可选规格与单位按行存储，行序就是展示顺序。
type Product struct {
	Details ProductDetails
	CatalogData
	ID                                                                           int64
	Name, Model, SKU, Description, Specs, Units, LeadTime, Origin, Terms, Status string
	MOQ, Revision                                                                int
}

func (p Product) Specifications() []string { return strings.Split(p.Specs, "\n") }
func (p Product) UnitOptions() []string    { return strings.Split(p.Units, "\n") }
func (p Product) StatusText() string {
	return map[string]string{"draft": "草稿", "published": "已发布", "offline": "已下架"}[p.Status]
}

// InquiryItem 是加入询价篮时的产品快照，提交时会核对版本。
type InquiryItem struct {
	Price, Currency, Lead        string
	EnglishName                  string   `json:",omitempty"`
	UnitOptions                  []string `json:",omitempty"`
	ProductID                    int64
	Revision                     int
	Name, Model, SKU, Spec, Unit string
	Quantity                     int
}
type Basket struct {
	Token string
	Items []InquiryItem
}
type ContactInfo struct {
	Custom                                                                                   map[string]string
	Device, Referrer                                                                         string
	Phone, WhatsApp, Port, Website, Kind, Language, Medium, Term, Content, Landing, FileType string
}
type Contact struct {
	Info                                                     ContactInfo
	Attachment                                               []byte `json:"-"`
	Name, Email, Company, Country, Message, Source, Campaign string
}
type Inquiry struct {
	ID int64
	Contact
	Items             []InquiryItem
	CreatedAt         time.Time
	Status, MailState string
}

func (i Inquiry) StatusText() string {
	return map[string]string{"new": "新询盘", "contacted": "已联系", "quoted": "已报价", "won": "已成交", "lost": "已流失", "spam": "垃圾询盘"}[i.Status]
}
