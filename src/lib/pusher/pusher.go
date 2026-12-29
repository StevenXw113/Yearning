// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package pusher

import (
	"Yearning-go/src/model"
	"context"
	"crypto/tls"
	"fmt"
	"github.com/cookieY/yee/logger"
	"github.com/wneessen/go-mail"
	"net"
	"strings"
)

const testMail = `
<html>
<body>
	<div style="text-align:center;">
		<h1>Yearning</h1>
		<h2>此邮件是测试邮件！</h2>
	</div>
</body>
</html>
`

var TmplMail = `
<html>
<body>
<h1>Yearning 工单%s通知</h1>
<br><p>工单号: %s</p>
<br><p>发起人: %s</p>
<br><p>地址: <a href="%s">%s</a></p>
<br><p>状态: %s</p>
</body>
</html>
`

var Tmpl2Mail = `
<html>
<body>
<h1>Yearning 工单%s通知</h1>
<br><p>工单号: %s</p>
<br><p>发起人: %s</p>
<br><p>下一步操作人: %s <p>
<br><p>地址: <a href="%s">%s</a></p>
<br><p>状态: %s</p>
</body>
</html>
`

func NewMessagePusher(orderId string) *Msg {
	return &Msg{orderId: orderId}
}

// SystemAlert 通过日志和已配置的钉钉群通知基础设施异常，调用方负责去重。
func SystemAlert(subject, content string) {
	msg := *model.GloMessage.Load()
	if msg.Ding && msg.WebHook != "" {
		go PusherMessages(msg, fmt.Sprintf("【%s】\n%s", subject, content))
	}
	logger.DefaultLogger.Errorf("系统告警: %s: %s", subject, content)
}

func (m *Msg) Order() *Msg {
	var user model.CoreMember
	var order model.CoreSqlOrder
	model.DB().Select("work_id,username,text,assigned,source").Where("work_id =?", m.orderId).First(&order)
	model.DB().Select("email").Where("username = ?", order.Username).First(&user)
	m.ll.ToUser = []model.CoreMember{user}
	m.ll.Message = *model.GloMessage.Load()
	m.orderInfo = order
	return m
}

func (m *Msg) Query() *Msg {
	var user model.CoreMember
	var order model.CoreQueryOrder
	model.DB().Select("work_id,username,text,assigned").Where("work_id =?", m.orderId).First(&order)
	model.DB().Select("email").Where("username = ?", order.Username).First(&user)
	m.ll.ToUser = []model.CoreMember{user}
	m.ll.Message = *model.GloMessage.Load()
	m.queryInfo = order
	return m
}

func (m *Msg) QueryBuild(status StatusType) *OrderTPL {
	tpl := new(OrderTPL)
	tpl.ll = m.ll
	switch status {
	case RejectStatus:
		tpl.pushTpl = dingMsgTplHandler("已驳回", m.queryInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "查询申请", m.queryInfo.WorkId, m.queryInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已驳回")
	case AgreeStatus:
		tpl.pushTpl = dingMsgTplHandler("已同意", m.queryInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "查询申请", m.queryInfo.WorkId, m.queryInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已同意")
	case SummitStatus:
		model.DB().Select("email").Where("username IN (?)", strings.Split(m.queryInfo.Assigned, ",")).Find(&m.ll.ToUser)
		tpl.pushTpl = dingMsgTplHandler("已提交", m.queryInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "查询申请", m.queryInfo.WorkId, m.queryInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已提交")
	default:
		model.DefaultLogger.Error("unknown status")
	}
	return tpl
}

func (m *Msg) OrderBuild(status StatusType) *OrderTPL {
	tpl := new(OrderTPL)
	tpl.ll = m.ll
	switch status {
	case ExecuteStatus:
		tpl.pushTpl = dingMsgTplHandler("已执行", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "执行", m.orderInfo.WorkId, m.orderInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "执行成功")
	case RejectStatus:
		tpl.pushTpl = dingMsgTplHandler("已驳回", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "查询申请", m.orderInfo.WorkId, m.orderInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已驳回")
	case SummitStatus:
		model.DB().Select("email").Where("username IN (?)", strings.Split(m.orderInfo.Assigned, ",")).Find(&m.ll.ToUser)
		tpl.pushTpl = dingMsgTplHandler("已提交", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "提交", m.orderInfo.WorkId, m.orderInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已提交")
	case FailedStatus:
		tpl.pushTpl = dingMsgTplHandler("执行失败", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "执行", m.orderInfo.WorkId, m.orderInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "执行失败")
	case NextStepStatus:
		model.DB().Select("email").Where("username IN (?)", strings.Split(m.orderInfo.Assigned, ",")).Find(&m.ll.ToUser)
		tpl.pushTpl = dingMsgTplHandler("已转交至下一操作人", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(Tmpl2Mail, "转交", m.orderInfo.WorkId, m.orderInfo.Username, m.orderInfo.Assigned, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已转交至下一操作人")
	case UndoStatus:
		tpl.pushTpl = dingMsgTplHandler("已撤销", m.orderInfo)
		tpl.mailTpl = fmt.Sprintf(TmplMail, "提交", m.orderInfo.WorkId, m.orderInfo.Username, model.GloOther.Load().Domain, model.GloOther.Load().Domain, "已撤销")
	default:
		model.DefaultLogger.Error("unknown status")
	}
	return tpl
}

func (tpl *OrderTPL) Push() {
	message := model.GloMessage.Load()
	if message.Mail {
		for _, i := range tpl.ll.ToUser {
			if i.Email != "" {
				go SendMail(i.Email, tpl.ll.Message, tpl.mailTpl)
			}
		}
	}
	if message.Ding {
		if message.WebHook != "" {
			go PusherMessages(tpl.ll.Message, tpl.pushTpl)
		}
	}
}

// SendMail 通过 SMTP 发送告警邮件。
func SendMail(addr string, cfg model.Message, tmpl string) {
	if err := sendMail(context.Background(), addr, cfg, tmpl); err != nil {
		logger.DefaultLogger.Error("SMTP notification failed")
	}
}

func TestMail(ctx context.Context, cfg model.Message) error {
	return sendMail(ctx, cfg.ToUser, cfg, testMail)
}

func sendMail(ctx context.Context, addr string, cfg model.Message, tmpl string) error {
	m := mail.NewMsg()
	if err := m.From(cfg.User); err != nil {
		return err
	}
	if err := m.To(addr); err != nil {
		return err
	}
	m.Subject("Yearning消息推送!")
	m.SetBodyString(mail.TypeTextHTML, tmpl)
	opts := []mail.Option{
		mail.WithPort(cfg.Port),
		mail.WithSMTPAuth(mail.SMTPAuthPlain),
		mail.WithUsername(cfg.User),
		mail.WithPassword(cfg.Password),
		// gomail 语义:非 SSL 走机会性 STARTTLS(服务器支持才升级,不支持则明文投递)
		mail.WithTLSPolicy(mail.TLSOpportunistic),
	}
	if cfg.Ssl {
		opts = append(opts, mail.WithSSLPort(false))
	}
	// go-mail's context only bounds dialing. Close a test connection on request
	// cancellation as well, including while waiting for SMTP DATA acceptance.
	if ctx.Done() != nil {
		lifetime, cancel := context.WithCancel(ctx)
		defer cancel()
		opts = append(opts, mail.WithDialContextFunc(func(dialCtx context.Context, network, address string) (net.Conn, error) {
			dial := (&net.Dialer{}).DialContext
			if cfg.Ssl {
				dial = (&tls.Dialer{Config: &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}}).DialContext
			}
			c, err := dial(dialCtx, network, address)
			if err == nil {
				context.AfterFunc(lifetime, func() { _ = c.Close() })
			}
			return c, err
		}))
	}
	c, err := mail.NewClient(cfg.Host, opts...)
	if err != nil {
		return err
	}
	err = c.DialAndSendWithContext(ctx, m)
	// Once DATA was accepted, a later RSET/QUIT error must not prompt a retry.
	if m.IsDelivered() {
		return nil
	}
	return err
}
