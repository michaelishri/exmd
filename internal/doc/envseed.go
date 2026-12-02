package doc

// EnvVar is one name=value pair from an environment layer.
type EnvVar struct {
	Name  string
	Value string
}

// EnvLayer is one source of starting values for globals: the shell, a .env
// file, or an --env-file. Source names it for display.
type EnvLayer struct {
	Source string
	// Declare makes every variable of the layer a global, even one the
	// frontmatter does not declare. Without it only declared names are
	// seeded and the rest stay plain host environment.
	Declare bool
	Vars    []EnvVar
}

// EnvSeed is the starting value an environment layer gave a global.
type EnvSeed struct {
	Value  string
	Source string
}

// ApplyEnv seeds globals from environment layers, lowest priority first: a
// later layer replaces an earlier one. The result sits between a global's
// frontmatter default and a launch-time override (SPEC.md §2.2).
func (d *Document) ApplyEnv(layers []EnvLayer) {
	for _, layer := range layers {
		for _, v := range layer.Vars {
			if _, declared := d.Globals[v.Name]; !declared {
				if !layer.Declare {
					continue
				}
				if d.Globals == nil {
					d.Globals = map[string]*string{}
				}
				d.Globals[v.Name] = nil
			}
			if d.EnvSeeds == nil {
				d.EnvSeeds = map[string]EnvSeed{}
			}
			d.EnvSeeds[v.Name] = EnvSeed{Value: v.Value, Source: layer.Source}
		}
	}
}

// EnvSeeded reports whether name currently holds exactly the value an
// environment layer gave it. Such a value is not saved with a session: it can
// be a secret and is read from the environment again on resume.
func (d *Document) EnvSeeded(name, value string) bool {
	seed, ok := d.EnvSeeds[name]
	return ok && seed.Value == value
}
