package domain

import (
	"errors"
	"slices"
)

var ErrMCPContactTools = errors.New("Revisa los permisos de Contactos. Elige herramientas válidas sin repetirlas. Dot requiere un solo número, sin grupos ni avisos.")

// The same allowlist backs account configuration and the OAuth disclosure.
// Unknown operations never inherit the rights of another contact tool.
var contactToolLabels = map[string]string{
	"search_contacts":           "Buscar contactos de la cuenta.",
	"get_contact":               "Consultar los datos de una ficha de contacto.",
	"lookup_contacts":           "Consultar contactos por lotes y detectar coincidencias.",
	"create_contact":            "Crear contactos en la cuenta.",
	"update_contact":            "Actualizar los datos de los contactos, incluidos los ya sincronizados con Google.",
	"list_contact_tags":         "Consultar el catálogo de etiquetas.",
	"create_contact_tag":        "Crear etiquetas en el catálogo de la cuenta.",
	"set_contact_tags":          "Asignar y quitar etiquetas. Las reglas de eventos pueden añadir o retirar participantes.",
	"list_contact_observations": "Leer las observaciones de los contactos.",
	"add_contact_observation":   "Registrar observaciones en los contactos.",
	"get_contact_google_sync":   "Consultar la sincronización con Google Contacts.",
	"sync_contact_google":       "Activar la sincronización y enviar los datos del contacto a Google Contacts.",
}

func ValidMCPContactTool(name string) bool { return contactToolLabels[name] != "" }

func NormalizeMCPContactTools(names []string) ([]string, error) {
	if names == nil || len(names) > len(contactToolLabels) {
		return nil, ErrMCPContactTools
	}
	tools := slices.Clone(names)
	slices.Sort(tools)
	for i, name := range tools {
		if !ValidMCPContactTool(name) || i > 0 && tools[i-1] == name {
			return nil, ErrMCPContactTools
		}
	}
	return tools, nil
}

func (c *MCPClient) CanGrantContactTools() bool {
	if len(c.ContactTools) == 0 || c.ContactRevision <= 0 || c.EventsRepliesOnly {
		return false
	}
	if c.ContactsOnly {
		return !c.AllowSend && !c.SendOnly && !c.EventsEnabled && c.LineDeviceID == nil
	}
	return !c.EventsEnabled || (c.AllowSend && !c.EventsGroupMentions && len(c.EventsAuthorizedPhones) == 1 && !c.NoticesEnabled())
}

func (c *MCPClient) ContactToolLabels() []string {
	labels := make([]string, len(c.ContactTools))
	for i, name := range c.ContactTools {
		labels[i] = contactToolLabels[name]
	}
	return labels
}
