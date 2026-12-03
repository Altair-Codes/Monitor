package detector

import (
	"testing"
)

func TestParseLsConfLine(t *testing.T) {
	line := "-rw-r--r-- 1 root root 2.4K Oct 15 10:30 /etc/nginx/conf/vhost/minzheng.conf"
	f := parseLsConfLine(line)
	if f.Path != "/etc/nginx/conf/vhost/minzheng.conf" {
		t.Fatalf("expected path /etc/nginx/conf/vhost/minzheng.conf, got %s", f.Path)
	}
	if f.Name != "minzheng.conf" {
		t.Fatalf("expected name minzheng.conf, got %s", f.Name)
	}
	if f.Dir != "/etc/nginx/conf/vhost" {
		t.Fatalf("expected dir /etc/nginx/conf/vhost, got %s", f.Dir)
	}
	if f.SizeHuman != "2.4K" {
		t.Fatalf("expected size 2.4K, got %s", f.SizeHuman)
	}
}

func TestParseLsConfLineSimple(t *testing.T) {
	line := "/etc/nginx/nginx.conf"
	f := parseLsConfLine(line)
	if f.Path != "/etc/nginx/nginx.conf" {
		t.Fatalf("expected path /etc/nginx/nginx.conf, got %s", f.Path)
	}
	if f.Name != "nginx.conf" {
		t.Fatalf("expected name nginx.conf, got %s", f.Name)
	}
}
