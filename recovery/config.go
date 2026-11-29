package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
)

type networkConfig struct {
	listen    netip.AddrPort
	subnet    netip.Prefix
	gateway   netip.Addr
	broadcast netip.Addr
}

func readConfig(path string) (networkConfig, error) {
	var cfg networkConfig
	f, err := os.Open(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	const maxSize = 4096
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || len(data) > maxSize {
		return cfg, errors.New("invalid configuration size")
	}
	var input struct {
		Listen  string `json:"listen"`
		Subnet  string `json:"subnet"`
		Gateway string `json:"gateway"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return cfg, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return cfg, errors.New("unexpected configuration data")
	}
	listen, err := netip.ParseAddrPort(input.Listen)
	if err != nil || !listen.Addr().Is4() || !listen.Addr().IsPrivate() || listen.Port() == 0 {
		return cfg, errors.New("invalid listen endpoint")
	}
	subnet, err := netip.ParsePrefix(input.Subnet)
	if err != nil || !subnet.Addr().Is4() || subnet != subnet.Masked() || subnet.Bits() > 30 || !subnet.Contains(listen.Addr()) {
		return cfg, errors.New("invalid local subnet")
	}
	end := subnet.Addr().As4()
	for bit := subnet.Bits(); bit < 32; bit++ {
		end[bit/8] |= 1 << (7 - bit%8)
	}
	last := netip.AddrFrom4(end)
	if !subnet.Addr().IsPrivate() || !last.IsPrivate() {
		return cfg, errors.New("subnet must be private")
	}
	gateway, err := netip.ParseAddr(input.Gateway)
	if err != nil || !gateway.Is4() || !subnet.Contains(gateway) || gateway == listen.Addr() || gateway == subnet.Addr() || gateway == last ||
		listen.Addr() == subnet.Addr() || listen.Addr() == last {
		return cfg, errors.New("invalid host or gateway")
	}
	return networkConfig{listen, subnet, gateway, last}, nil
}

func (c networkConfig) allows(peer netip.Addr) bool {
	return c.subnet.Contains(peer) && peer != c.gateway && peer != c.broadcast && peer != c.subnet.Addr()
}
