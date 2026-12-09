// Package arca implements clients for the ARCA (ex AFIP) SOAP web services
// used by the app: WSAA, WSFEv1, WSFEXv1, ws_sr_constancia_inscripcion and
// Ventanilla Electrónica (veconsumerws).
package arca

import (
	"errors"
	"fmt"
)

// Env selects which ARCA environment the app talks to.
type Env string

const (
	// EnvMock never talks to ARCA: every call is answered by an in-memory fake.
	EnvMock Env = "mock"
	// EnvHomo is ARCA's homologación (testing) environment.
	EnvHomo Env = "homo"
	// EnvProd is ARCA's production environment. Invoices issued here are real.
	EnvProd Env = "prod"
)

// WSAA service identifiers (the <service> element of the TRA).
const (
	ServiceWSFE   = "wsfe"
	ServiceWSFEX  = "wsfex"
	ServicePadron = "ws_sr_constancia_inscripcion"
	ServiceVE     = "veconsumerws"
)

// Endpoints holds the SOAP endpoint of each service for one environment.
type Endpoints struct {
	WSAA   string
	WSFE   string
	WSFEX  string
	Padron string
	VE     string
}

// Endpoints per environment, taken from the developer manuals:
//   - WSAA: Especificación Técnica WSAA 1.2.2
//   - WSFEv1: Manual del desarrollador RG 4291 v4.8
//   - WSFEXv1: Manual del desarrollador v3.1.0
//   - Padrón: ws_sr_constancia_inscripcion v4.1
//   - VE: VE-CU-WS-Consumir-Comunicaciones v1.4.0
var endpoints = map[Env]Endpoints{
	EnvHomo: {
		WSAA:  "https://wsaahomo.afip.gov.ar/ws/services/LoginCms",
		WSFE:  "https://wswhomo.afip.gov.ar/wsfev1/service.asmx",
		WSFEX: "https://wswhomo.afip.gov.ar/wsfexv1/service.asmx",
		// awshomo.arca.gob.ar no envía el certificado intermedio (Sectigo OV R36); este host sí.
		Padron: "https://awshomo.afip.gov.ar/sr-padron/webservices/personaServiceA5",
		VE:     "https://stable-middleware-tecno-ext.afip.gob.ar/ve-ws/services/veconsumer",
	},
	EnvProd: {
		WSAA:   "https://wsaa.afip.gov.ar/ws/services/LoginCms",
		WSFE:   "https://servicios1.afip.gov.ar/wsfev1/service.asmx",
		WSFEX:  "https://servicios1.afip.gov.ar/wsfexv1/service.asmx",
		Padron: "https://aws.arca.gob.ar/sr-padron/webservices/personaServiceA5",
		VE:     "https://infraestructura.afip.gob.ar/ve-ws/services/veconsumer",
	},
}

// ErrProductionLocked is returned when production is selected without the
// explicit opt-in flag.
var ErrProductionLocked = errors.New("ARCA_ENV=prod está bloqueado: definí ARCA_ALLOW_PRODUCTION=true sólo cuando todo esté validado en homologación")

// ParseEnv validates the environment name and enforces the production lock.
func ParseEnv(name string, allowProduction bool) (Env, error) {
	switch Env(name) {
	case EnvMock, EnvHomo:
		return Env(name), nil
	case EnvProd:
		if !allowProduction {
			return "", ErrProductionLocked
		}
		return EnvProd, nil
	default:
		return "", fmt.Errorf("ARCA_ENV inválido %q (usá mock, homo o prod)", name)
	}
}

// EndpointsFor returns the endpoints of a real environment.
func EndpointsFor(env Env) (Endpoints, error) {
	ep, ok := endpoints[env]
	if !ok {
		return Endpoints{}, fmt.Errorf("el entorno %q no tiene endpoints", env)
	}
	return ep, nil
}
