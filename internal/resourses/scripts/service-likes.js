document.querySelectorAll('.like-btn[data-service-id]').forEach(function (button) {
    button.addEventListener('click', async function () {
        var wasLiked = button.getAttribute('aria-pressed') === 'true';
        var nextLike = wasLiked ? 0 : 1;
        button.disabled = true;

        try {
            var response = await fetch('/api/services/' + button.dataset.serviceId + '/like', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ like: nextLike })
            });
            var result = await response.json();
            if (!response.ok || result.status !== 'success') {
                throw new Error(result.message || 'Не удалось сохранить лайк');
            }

            var isLiked = result.data.is_liked === 1;
            var count = button.querySelector('.like-count');
            var currentCount = Number(count.textContent) || 0;
            if (isLiked !== wasLiked) {
                count.textContent = String(Math.max(0, currentCount + (isLiked ? 1 : -1)));
            }
            button.setAttribute('aria-pressed', String(isLiked));
            button.setAttribute('aria-label', isLiked ? 'Убрать лайк' : 'Поставить лайк');
            button.querySelector('.like-icon').textContent = isLiked ? '\u2665' : '\u2661';
            button.classList.toggle('liked', isLiked);
        } catch (error) {
            button.setAttribute('aria-label', error.message);
        } finally {
            button.disabled = false;
        }
    });
});