package micronova

import (
	"strconv"
	"strings"

	"github.com/rs/zerolog/log"
)

const (
	setPowerOn        = "on"
	setPowerOff       = "off"
	statusManagedGet  = 232
	statusManagedOn   = 85
	statusManagedOff  = 170
	statusManagedMask = 65535
	powerCommand      = "power"
)

func receiveCommand(topic string, value string) {
	lastSlashIdx := strings.LastIndex(topic, "/")

	if lastSlashIdx == -1 {
		log.Warn().Msgf("Incorrect Topic: %s", topic)
		return
	}

	command := topic[lastSlashIdx+1:]

	log.Debug().Msgf("Command: %s=%s", command, value)

	// Check and update session before calling API
	checkSession()

	if command == powerCommand {
		// Switch device on/off
		SetPower(value)
	} else {
		SetParameterByTitle(command, value)
	}
	updateMqtt = true
}

func SetPower(command string) {
	topicStart := dm.Config.Mqtt.BaseTopic + "/" + deviceName + "/"

	switch command {
	case powerOn:
		if err := writeDevice(statusManagedGet, statusManagedOn, statusManagedMask); err != nil {
			log.Error().Err(err).Msg("could not send PowerOn command")
			return
		}
		actions.reset()
		log.Info().Msg("Power On")
		queue.Publish(topicStart+"power", setPowerOn)
	case powerOff:
		if err := writeDevice(statusManagedGet, statusManagedOff, statusManagedMask); err != nil {
			log.Error().Err(err).Msg("could not send PowerOff command")
			return
		}
		log.Info().Msg("Power Off")
		queue.Publish(topicStart+"power", setPowerOff)
	default:
		log.Warn().Msgf("Invalid power value: %s", command)
	}
}

func SetParameterByTitle(title string, val string) {
	found := false
	for _, param := range parameters {
		if title == param.title {
			value, err := strconv.Atoi(val)
			if err != nil {
				log.Error().Msgf("Incorrect parameter: %v", err)
				return
			}
			setParameter(param, value)
			found = true
			break
		}
	}
	if !found {
		log.Warn().Msgf("Parameter '%s' not found", title)
	}
}

func SetParameterByRegKey(key string, value int) {
	found := false
	for _, par := range parameters {
		if par.regKey == key {
			setParameter(par, value)
			found = true
			break
		}
	}
	if !found {
		log.Warn().Msgf("Parameter with key '%s' not found", key)
	}
}

func setParameter(param parameter, value int) {
	if value > param.maximum {
		log.Error().Msgf("%s value %d is greater than maximum (%d)", param.title, value, param.maximum)
		return
	}
	if value < param.minimum {
		log.Error().Msgf("%s value %d is lower than minimum (%d)", param.title, value, param.minimum)
		return
	}

	// only send updated values to Micronova
	if value != param.value {
		log.Info().Msgf("MQTT command: Set Parameter %s to %d", param.title, value)

		// Send the device parameter to Micronova
		if err := writeDevice(param.offset, value, param.mask); err != nil {
			log.Error().Err(err).Msgf("could not set parameter %s", param.title)
		}
	}
}
