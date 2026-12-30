package micronova

import (
	"encoding/json"
	"fmt"
	"math"
	"micronova2mqtt/homeassistant"
	"strconv"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/rs/zerolog/log"
)

const (
	statusOff           = 0
	statusIgnition      = 1
	statusAwaitingFlame = 2
	statusStarting      = 3
	statusOn            = 4
	statusCleaning      = 5
	statusShutOff       = 6
	statusStandBy       = 7
	statusAlarm         = 8
	statusMemAlarm      = 9
)

type param struct {
	Display string  `json:"display"`
	Value   float64 `json:"value"`
}

func getParameters() (items []int, masks []int) {
	for _, par := range parameters {
		items = append(items, par.offset)
		masks = append(masks, par.mask)

		log.Trace().Msgf("Parameter %s: item=%v,mask=%v", par.regKey, par.offset, par.mask)
	}
	return
}

func getText(value int, formulaStr string, format string, valueDescr []valueDescr) string {
	var text string
	if len(valueDescr) > 0 {
		for _, descr := range valueDescr {
			if descr.Value == value {
				text = descr.Description
				break
			}
		}
	}

	if text == "" {
		calculatedValue := getCalculated(value, formulaStr)
		formatStr := strings.Replace(format, "{0}", "%v", -1)
		text = fmt.Sprintf(formatStr, calculatedValue)
	}
	return text
}

func getCalculated(value int, formulaStr string) float64 {
	calc := strings.ReplaceAll(formulaStr, "#", "x")

	program, err := expr.Compile(calc,
		expr.Env(map[string]any{"x": float64(0)}),
		expr.AsFloat64(),
		expr.Function(
			"int",
			func(params ...any) (any, error) {
				return math.Round(params[0].(float64)), nil
			},
			new(func(float64) float64),
		),
	)
	if err != nil {
		log.Error().Err(err).Msgf("Formula calculation error: %s", calc)
		return -1
	}

	out, err := expr.Run(program, map[string]any{"x": float64(value)})
	if err != nil {
		log.Error().Err(err).Msgf("Formula evaluation error: %s", calc)
		return -1
	}

	return out.(float64)
}

func isActive() bool {
	if state != stateOffline {
		for _, par := range parameters {
			if par.regKey == "status_get" {
				if par.value == statusOff {
					state = stateInactive
					return false
				} else {
					if state != stateActive {
						actions.reset()
						log.Info().Msg("Power is On")
						state = stateActive
					}
					return true
				}
			}
		}
	}
	return false
}

func publishParameters() {
	topicStart := dm.Config.Mqtt.BaseTopic + "/" + deviceName + "/"
	power := "off"

	for _, par := range parameters {
		key := par.regKey
		if par.regKey == "status_get" {
			switch par.value {
			case statusIgnition, statusAwaitingFlame:
				power = "on"
			case statusStarting, statusOn:
				power = "on"
			case statusCleaning, statusStandBy:
				power = "on"
			}
		}
		if len(par.title) != 0 {
			key = par.title
		}

		// Publish parameter to MQTT
		jsonParam := param{
			Display: par.text,
			Value:   par.realValue,
		}

		// Marshal JSON
		payload, err := json.Marshal(jsonParam)
		if err != nil {
			log.Error().Err(err).Msgf("Failed to marshal parameter %s", key)
		}

		log.Debug().Msgf("MQTT message: %s = %s", key, string(payload))
		queue.Publish(topicStart+key, string(payload))
	}

	// Publish Power state
	queue.Publish(topicStart+"power", power)
}

func createHAConfig(publisher Queue) homeassistant.HADiscovery {

	var discovery homeassistant.HADiscovery

	discovery.Publisher = publisher

	discovery.DeviceName = deviceName

	device := homeassistant.HADevice{
		Identifiers:  []string{deviceSerial},
		Name:         deviceName,
		Model:        deviceModel,
		Manufacturer: dm.Config.Micronova.Brand,
	}

	for _, par := range parameters {
		var entity homeassistant.HAEntityConfig

		if par.regKey[len(par.regKey)-3:] == "set" {
			if len(par.valueDescr) > 0 {
				entity.Component = "select"
				options := make([]string, 0, len(par.valueDescr)+1)
				for _, value := range par.valueDescr {
					options = append(options, value.Description)
				}

				for i := par.minimum + len(par.valueDescr); i <= par.maximum; i += par.step {
					options = append(options, strconv.Itoa(i))
				}

				commandTemplate := "{% set indexes = {"
				for i := 0; i < len(options); i++ {
					commandTemplate += "'" + options[i] + "': " + strconv.Itoa(i)
					if i < len(options)-1 {
						commandTemplate += ","
					}
				}
				commandTemplate += "} %}{{ indexes[value] }}"

				entity.Options = options
				entity.StateTopic = fmt.Sprintf("%s/%s/%s", dm.Config.Mqtt.BaseTopic, deviceName, par.title)
				entity.CommandTemplate = commandTemplate
				entity.ValueTemplate = "{{ value_json.display}}"
			} else {
				entity.Component = "number"
				entity.StateTopic = fmt.Sprintf("%s/%s/%s", dm.Config.Mqtt.BaseTopic, deviceName, par.title)
				entity.ValueTemplate = "{{ value_json.value}}"
			}
			entity.CommandTopic = fmt.Sprintf("%s/%s/command/%s", dm.Config.Mqtt.BaseTopic, deviceName, par.title)
		} else {
			entity.Component = "sensor"
			if len(par.valueDescr) > 0 {
				entity.DeviceClass = "enum"
				options := make([]string, 0, len(par.valueDescr)+1)
				for _, value := range par.valueDescr {
					options = append(options, value.Description)
				}
				for i := par.minimum + len(par.valueDescr); i <= par.maximum; i += par.step {
					options = append(options, strconv.Itoa(i))
				}
				entity.Options = options
				entity.StateTopic = fmt.Sprintf("%s/%s/%s", dm.Config.Mqtt.BaseTopic, deviceName, par.title)
				entity.ValueTemplate = "{{ value_json.display}}"
			} else {
				entity.StateTopic = fmt.Sprintf("%s/%s/%s", dm.Config.Mqtt.BaseTopic, deviceName, par.title)
				if strings.Contains(strings.ToLower(par.regKey), "temp") {
					entity.DeviceClass = "temperature"
				}
				entity.ValueTemplate = "{{ value_json.value}}"
			}
		}
		entity.Name = par.title
		entity.ObjectId = par.regKey
		entity.UniqueId = par.regKey
		if entity.Component != "select" {
			entity.Min = 1
			entity.Max = par.maximum
			entity.Step = par.step
		}
		entity.Device = device
		if par.format != "" {
			entity.UnitOfMeasurement = strings.Trim(strings.Replace(par.format, "{0}", "", -1), " ")
		}

		// Select icon
		if strings.Contains(strings.ToLower(par.regKey), "temp") {
			entity.Icon = "mdi:thermometer"
		} else if strings.Contains(strings.ToLower(par.regKey), "calendar") {
			entity.Icon = "mdi:calendar"
		} else if strings.Contains(strings.ToLower(par.regKey), "chrono") {
			entity.Icon = "mdi:calendar-month-outline"
		} else if strings.Contains(strings.ToLower(par.regKey), "clock") {
			entity.Icon = "mdi:clock"
		} else if strings.Contains(strings.ToLower(par.regKey), "alarm") {
			entity.Icon = "mdi:alarm-light"
		} else if strings.Contains(strings.ToLower(par.regKey), "canalization") {
			entity.Icon = "mdi:air-filter"
		} else if strings.Contains(strings.ToLower(par.regKey), "vent") {
			entity.Icon = "mdi:fan"
		} else if strings.Contains(strings.ToLower(par.regKey), "power") {
			entity.Icon = "mdi:fire"
		} else {
			if entity.Component == "number" {
				// set
				entity.Icon = "mdi:cog"
			} else {
				entity.Icon = "mdi:information-variant-circle"
			}
		}

		discovery.Entities = append(discovery.Entities, entity)
	}

	entity := homeassistant.HAEntityConfig{
		Component:    "switch",
		Name:         "Power",
		Icon:         "mdi:power",
		DeviceClass:  "switch",
		UniqueId:     "power",
		CommandTopic: fmt.Sprintf("%s/%s/command/power", dm.Config.Mqtt.BaseTopic, deviceName),
		PayloadOn:    powerOn,
		PayloadOff:   powerOff,
		StateTopic:   fmt.Sprintf("%s/%s/power", dm.Config.Mqtt.BaseTopic, deviceName),
		StateOn:      "on",
		StateOff:     "off",
		Device:       device,
	}

	discovery.Entities = append(discovery.Entities, entity)

	return discovery
}

func sanitizeDeviceName(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'):
			b = append(b, c)
		case c == ' ':
			b = append(b, '_')
		}
	}
	return string(b)
}
