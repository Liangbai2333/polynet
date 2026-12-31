package fixtures

import "github.com/liangbai2333/polynet/apps/desktop/internal/model"

// What somebody fills in to join a network (Fixtures+Joining.swift).

const LoginPage = "https://login.tailscale.com/a/1a2b3c4d"

// WorkshopSettings are those of Workshop, without the password.
func WorkshopSettings() model.Settings {
	return model.Settings{EasyTier: &model.EasyTierSettings{
		NetworkName: "my-workshop", Nodes: []string{"tcp://node.example.com:11010"}, Address: "10.200.0.5/24", AcceptRoutes: true,
	}}
}

// Fill fills in fields that there is one of.
func Fill(f model.Form, values map[model.FieldKind]string) model.Form {
	for k, v := range values {
		f.Set(model.Field{Kind: k}, v)
	}
	return f
}

// TailscaleForm joins a tailnet that is called like this.
func TailscaleForm(name string) model.Form {
	return Fill(model.NewForm(model.Tailscale), map[model.FieldKind]string{model.NameField: name})
}

// EasyTierForm joins Workshop.
func EasyTierForm() model.Form {
	s := WorkshopSettings().EasyTier
	return Fill(model.NewForm(model.EasyTier), map[model.FieldKind]string{
		model.NameField: "workshop", model.NetworkNameField: s.NetworkName, model.SecretField: "correct-horse",
		model.NodeField: s.Nodes[0], model.AddressField: s.Address,
	})
}
