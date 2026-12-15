package contract

type TaskStatus string

const (
	TaskPending     TaskStatus = "pending"
	TaskRunning     TaskStatus = "running"
	TaskCompleted   TaskStatus = "completed"
	TaskFailed      TaskStatus = "failed"
	TaskCanceled    TaskStatus = "canceled"
	TaskTimeout     TaskStatus = "timeout"
	TaskInterrupted TaskStatus = "interrupted"
	TaskNeedsReview TaskStatus = "needs_review"
)

type ReviewStatus string

const (
	ReviewPending  ReviewStatus = "pending_review"
	ReviewApproved ReviewStatus = "approved"
	ReviewRejected ReviewStatus = "rejected"
	ReviewDeferred ReviewStatus = "deferred"
)

var taskTransitions = map[TaskStatus]map[TaskStatus]bool{
	TaskPending:     {TaskRunning: true, TaskCanceled: true},
	TaskRunning:     {TaskCompleted: true, TaskFailed: true, TaskTimeout: true, TaskCanceled: true, TaskInterrupted: true},
	TaskCompleted:   {TaskNeedsReview: true},
	TaskFailed:      {TaskNeedsReview: true},
	TaskTimeout:     {TaskNeedsReview: true},
	TaskInterrupted: {TaskNeedsReview: true},
	TaskNeedsReview: {TaskCanceled: true},
}

var reviewTransitions = map[ReviewStatus]map[ReviewStatus]bool{
	ReviewPending:  {ReviewApproved: true, ReviewRejected: true, ReviewDeferred: true},
	ReviewDeferred: {ReviewPending: true},
	ReviewRejected: {ReviewPending: true},
}

func CanTransition(from, to TaskStatus) bool {
	return taskTransitions[from][to]
}

func CanReviewTransition(from, to ReviewStatus) bool {
	return reviewTransitions[from][to]
}

func (t TaskStatus) Label() string {
	switch t {
	case TaskPending:
		return "待执行"
	case TaskRunning:
		return "运行中"
	case TaskCompleted:
		return "已完成"
	case TaskFailed:
		return "失败"
	case TaskCanceled:
		return "已取消"
	case TaskTimeout:
		return "超时"
	case TaskInterrupted:
		return "中断"
	case TaskNeedsReview:
		return "待核实"
	default:
		return string(t)
	}
}

func (r ReviewStatus) Label() string {
	switch r {
	case ReviewPending:
		return "待复核"
	case ReviewApproved:
		return "人工通过"
	case ReviewRejected:
		return "人工不通过"
	case ReviewDeferred:
		return "暂缓交付"
	default:
		return string(r)
	}
}
