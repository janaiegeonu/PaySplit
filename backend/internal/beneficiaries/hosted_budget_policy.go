package beneficiaries

func hostedLookupAvailable(total, own int64) bool {
	return total >= 0 && own >= 0 && own <= total && total < 100 && own < 15
}
