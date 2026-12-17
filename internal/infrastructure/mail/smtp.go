package mail

import (
	"context"
	"crypto/tls"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"time"
)

type Sender struct{ Address, Username, Password, From string }

func (s Sender) SendRegistration(ctx context.Context, to, link string) error {
	return s.send(ctx, to, "Completa tu registro en MotRail", "Abre este enlace para crear tu contraseña de MotRail:\r\n"+link)
}

func (s Sender) SendInvitation(ctx context.Context, to, link string) error {
	return s.send(ctx, to, "Invitación a MotRail", "Te han invitado a unirte a una organización en MotRail. Abre el enlace y accede con este correo para aceptar. La invitación caduca a los siete días.\r\n"+link)
}

func (s Sender) send(ctx context.Context, to, subject, body string) error {
	host, _, err := net.SplitHostPort(s.Address)
	if err != nil {
		return err
	}
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return err
	}
	dialer := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	connection, err := dialer.DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return err
	}
	defer connection.Close()
	if err = connection.SetDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	client, err := smtp.NewClient(connection, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if err = client.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
		return err
	}
	if err = client.Mail(from.Address); err != nil {
		return err
	}
	if err = client.Rcpt(to); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	message := "From: " + from.String() + "\r\nTo: " + to + "\r\nSubject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + body + "\r\n"
	if _, err = writer.Write([]byte(message)); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}
