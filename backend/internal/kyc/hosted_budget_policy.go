package kyc

const hostedDailyLimit = 20
const hostedUserDailyLimit = 3

func hostedAttemptAvailable(total, own int64) bool {
	return total >= 0 && own >= 0 && own <= total && total < hostedDailyLimit && own < hostedUserDailyLimit
}
